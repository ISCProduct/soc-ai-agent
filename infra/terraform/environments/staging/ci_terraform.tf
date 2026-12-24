# GitHub Actions から staging の Terraform を plan する(差分検出)ための OIDC ロール。
# ワークフローは .github/workflows/terraform-staging.yml。長期のアクセスキーは使わない。
#
# plan 専用。apply 用のロールは作らない(staging の apply は手元で行う)。
# 構成は prod/ci_terraform.tf の plan ロールに揃える。
#
# 信頼の範囲: 同じリポジトリの PR のジョブと main(schedule と main 上の workflow_dispatch を含む)。
# 権限: ReadOnlyAccess + plan に要る読み取りだけ(設定のシークレット・refresh するシークレット/パラメータ・
# state と lock テーブルの読み取り)。データ本体の読み取りは明示的に拒否する。plan はロックを取らない。
#
# OIDC プロバイダは AWS アカウントにつき URL ごとに1つ。prod/ci_terraform.tf が作成済みなので
# ここでは data で参照する(同じアカウントで prod を先に apply している前提)。

data "aws_iam_openid_connect_provider" "github" {
  url = "https://token.actions.githubusercontent.com"
}

data "aws_iam_policy_document" "tf_plan_trust" {
  statement {
    actions = ["sts:AssumeRoleWithWebIdentity"]
    principals {
      type        = "Federated"
      identifiers = [data.aws_iam_openid_connect_provider.github.arn]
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
        "repo:${var.github_repository}:pull_request",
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
  # plan が値を読むシークレット(secret_version を持つもの)。
  # secret_version を増やしたらここにも足す(足さないと plan の refresh が AccessDenied になる)。
  tf_plan_secret_names = [
    "db",
    "app-env",
    "discord-backlog-bot",
  ]
  # 末尾の6文字は Secrets Manager が付けるランダムな接尾辞。
  tf_plan_secret_arns = concat(
    [
      for n in local.tf_plan_secret_names :
      "arn:aws:secretsmanager:${var.region}:${data.aws_caller_identity.current.account_id}:secret:${var.project_name}/${n}-??????"
    ],
    # 設定(tfvars・backend.hcl)は本番と同じ接頭辞 soc-app の下に置く
    ["arn:aws:secretsmanager:${var.region}:${data.aws_caller_identity.current.account_id}:secret:soc-app/terraform-staging-??????"],
  )
  # plan が値を読む SSM パラメータ(aws_ssm_parameter の refresh)
  tf_plan_ssm_arns = [
    "arn:aws:ssm:${var.region}:${data.aws_caller_identity.current.account_id}:parameter/${var.project_name}/*",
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
# ここで止まる。S3 は state だけ読める。state バケット名は backend.hcl にしか無いので形で書く。
# bootstrap は別の project_name で作るため、var.project_name を接頭辞に使わない。
data "aws_iam_policy_document" "tf_plan_deny_data" {
  statement {
    sid    = "DenyObjectReadsExceptState"
    effect = "Deny"
    actions = [
      "s3:GetObject",
      "s3:GetObjectVersion",
      "s3:GetObjectAttributes",
      "s3:GetObjectTorrent",
    ]
    not_resources = [
      "arn:aws:s3:::*-tfstate-*/staging/terraform.tfstate",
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
      "ssm:GetParameterHistory",
      "ec2:GetConsoleOutput",
      "ec2:GetConsoleScreenshot",
    ]
    resources = ["*"]
  }
  # state のロックテーブルの digest 読み取り(GetItem)だけは許す
  statement {
    sid     = "DenyItemReadsExceptStateLock"
    effect  = "Deny"
    actions = ["dynamodb:GetItem"]
    not_resources = [
      "arn:aws:dynamodb:${var.region}:${data.aws_caller_identity.current.account_id}:table/*-tfstate-lock",
    ]
  }
  statement {
    sid           = "DenyParameterValuesExceptPlanInputs"
    effect        = "Deny"
    actions       = ["ssm:GetParameter", "ssm:GetParameters", "ssm:GetParametersByPath"]
    not_resources = local.tf_plan_ssm_arns
  }
  # Lambda の設定(環境変数を含む)は staging の関数だけ読める(refresh に要る)
  statement {
    sid     = "DenyFunctionConfigExceptStaging"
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
