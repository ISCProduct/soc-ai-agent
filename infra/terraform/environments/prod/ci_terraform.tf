# GitHub Actions から本番の Terraform を動かすための OIDC とロール(SOCAIAGENT-979)。
# ワークフローは .github/workflows/terraform-prod.yml。長期のアクセスキーは使わない。
#
# 初回だけは手元で apply する(この apply が済むまでロールが無い)。
# 手順は docs/wiki/terraform-apply-runbook.md の「CD（GitHub Actions）」。
#
# 信頼の範囲:
#   - plan ロール: Environment `terraform-plan-pr` の PR のジョブ(承認者の承認後に動く)と main。
#     読み取りのみ(ReadOnlyAccess)で、読み取りも plan に要るもの(リソースの設定・state・
#     設定のシークレット・refresh するシークレット値)に限る(SOCAIAGENT-980)。plan はロックを取らない。
#   - apply ロール: Environment `production-terraform` のジョブだけ(承認者の承認後に動く。
#     デプロイブランチを main に制限する)。Deploy・定期ジョブが使う `production` とは分け、
#     AdministratorAccess を引き受けられるジョブを terraform-prod.yml の apply だけに絞る。
#     Terraform は IAM も含めて全リソースを作り替えるので AdministratorAccess を付ける。

resource "aws_iam_openid_connect_provider" "github" {
  url            = "https://token.actions.githubusercontent.com"
  client_id_list = ["sts.amazonaws.com"]
  tags           = local.tags
}

data "aws_iam_policy_document" "tf_plan_trust" {
  statement {
    actions = ["sts:AssumeRoleWithWebIdentity"]
    principals {
      type        = "Federated"
      identifiers = [aws_iam_openid_connect_provider.github.arn]
    }
    condition {
      test     = "StringEquals"
      variable = "token.actions.githubusercontent.com:aud"
      values   = ["sts.amazonaws.com"]
    }
    condition {
      test     = "StringEquals"
      variable = "token.actions.githubusercontent.com:sub"
      values = [
        # PR は承認付きの Environment を通したジョブだけ。main には Environment を付けない(sub が変わるため)
        "repo:${var.github_repository}:environment:terraform-plan-pr",
        "repo:${var.github_repository}:ref:refs/heads/main",
      ]
    }
  }
}

resource "aws_iam_role" "tf_plan" {
  name                 = "${var.project_name}-gha-terraform-plan"
  assume_role_policy   = data.aws_iam_policy_document.tf_plan_trust.json
  max_session_duration = 3600
  tags                 = local.tags
}

resource "aws_iam_role_policy_attachment" "tf_plan_readonly" {
  role       = aws_iam_role.tf_plan.name
  policy_arn = "arn:aws:iam::aws:policy/ReadOnlyAccess"
}

locals {
  # plan が値を読むシークレット: 設定(tfvars・backend.hcl)と、secret_version を持つもの。
  # secret_version を増やしたらここにも足す(足さないと plan の refresh が AccessDenied になる)。
  tf_plan_secret_names = [
    "terraform-prod",
    "db",
    "oauth",
    "email",
    "admin",
    "openai",
    "rag-internal",
    "service-secret",
    "bff-internal",
    "redis-url",
  ]
  # 末尾の6文字は Secrets Manager が付けるランダムな接尾辞。
  tf_plan_secret_arns = [
    for n in local.tf_plan_secret_names :
    "arn:aws:secretsmanager:${var.region}:${data.aws_caller_identity.current.account_id}:secret:${var.project_name}/${n}-??????"
  ]
}

# ReadOnlyAccess に含まれないもの: シークレットの値(secret_version の refresh と、tfvars の読み込み)。
data "aws_iam_policy_document" "tf_plan_secrets" {
  statement {
    actions   = ["secretsmanager:GetSecretValue"]
    resources = local.tf_plan_secret_arns
  }
}

resource "aws_iam_role_policy" "tf_plan_secrets" {
  name   = "read-project-secrets"
  role   = aws_iam_role.tf_plan.id
  policy = data.aws_iam_policy_document.tf_plan_secrets.json
}

# plan に要らないデータ本体の読み取りを明示的に拒否する。ReadOnlyAccess が今後広がっても
# ここで止まる。S3 は許可するキーを列挙する(state と、refresh するエラーページだけ)。
# state バケット名は backend.hcl にしか無いので形で書く。bootstrap は prod とは別の
# project_name で作るため、var.project_name を接頭辞に使わない(使うと state が読めない)。
data "aws_iam_policy_document" "tf_plan_deny_data" {
  statement {
    sid    = "DenyObjectReadsExceptPlanInputs"
    effect = "Deny"
    actions = [
      "s3:GetObject",
      "s3:GetObjectVersion",
      "s3:GetObjectAttributes",
      "s3:GetObjectTorrent",
    ]
    not_resources = [
      "arn:aws:s3:::*-tfstate-*/prod/terraform.tfstate",
      "arn:aws:s3:::${var.project_name}-errors-*/*",
    ]
  }
  statement {
    sid    = "DenyDataContentReads"
    effect = "Deny"
    actions = [
      "logs:GetLogEvents",
      "logs:FilterLogEvents",
      "logs:StartQuery",
      "logs:GetQueryResults",
      "logs:GetLogRecord",
      "logs:StartLiveTail",
      "logs:ListAnomalies",
      "dynamodb:GetItem",
      "dynamodb:BatchGetItem",
      "dynamodb:Query",
      "dynamodb:Scan",
      "dynamodb:PartiQLSelect",
      "dynamodb:GetRecords",
      "rds:DownloadDBLogFilePortion",
      "rds:DownloadCompleteDBLogFile",
      "ecr:BatchGetImage",
      "ecr:GetDownloadUrlForLayer",
      "lambda:ListFunctions",
      "ssm:GetParameter",
      "ssm:GetParameters",
      "ssm:GetParametersByPath",
      "ssm:GetParameterHistory",
      # 本番は EC2 を Terraform で持たない(Fargate)ので、起動設定の中身は plan に要らない
      "ec2:DescribeLaunchTemplateVersions",
      "ec2:GetLaunchTemplateData",
      "ec2:DescribeInstanceAttribute",
      "ec2:GetConsoleOutput",
      "ec2:GetConsoleScreenshot",
    ]
    resources = ["*"]
  }
  # Lambda の設定(環境変数を含む)は本番の関数だけ読める(refresh に要る)
  statement {
    sid     = "DenyFunctionConfigExceptProd"
    effect  = "Deny"
    actions = ["lambda:GetFunction", "lambda:GetFunctionConfiguration", "lambda:ListVersionsByFunction"]
    not_resources = [
      "arn:aws:lambda:${var.region}:${data.aws_caller_identity.current.account_id}:function:${var.project_name}-discord",
      "arn:aws:lambda:${var.region}:${data.aws_caller_identity.current.account_id}:function:${var.project_name}-discord:*",
    ]
  }
  statement {
    sid           = "DenySecretValuesExceptPlanInputs"
    effect        = "Deny"
    actions       = ["secretsmanager:GetSecretValue"]
    not_resources = local.tf_plan_secret_arns
  }
}

resource "aws_iam_role_policy" "tf_plan_deny_data" {
  name   = "deny-data-reads"
  role   = aws_iam_role.tf_plan.id
  policy = data.aws_iam_policy_document.tf_plan_deny_data.json
}

data "aws_iam_policy_document" "tf_apply_trust" {
  statement {
    actions = ["sts:AssumeRoleWithWebIdentity"]
    principals {
      type        = "Federated"
      identifiers = [aws_iam_openid_connect_provider.github.arn]
    }
    condition {
      test     = "StringEquals"
      variable = "token.actions.githubusercontent.com:aud"
      values   = ["sts.amazonaws.com"]
    }
    condition {
      test     = "StringEquals"
      variable = "token.actions.githubusercontent.com:sub"
      values   = ["repo:${var.github_repository}:environment:production-terraform"]
    }
  }
}

resource "aws_iam_role" "tf_apply" {
  name                 = "${var.project_name}-gha-terraform-apply"
  assume_role_policy   = data.aws_iam_policy_document.tf_apply_trust.json
  max_session_duration = 3600
  tags                 = local.tags
}

resource "aws_iam_role_policy_attachment" "tf_apply_admin" {
  role       = aws_iam_role.tf_apply.name
  policy_arn = "arn:aws:iam::aws:policy/AdministratorAccess"
}
