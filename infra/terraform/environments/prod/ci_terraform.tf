# GitHub Actions から本番の Terraform を動かすための OIDC とロール(SOCAIAGENT-979)。
# ワークフローは .github/workflows/terraform-prod.yml。長期のアクセスキーは使わない。
#
# 初回だけは手元で apply する(この apply が済むまでロールが無い)。
# 手順は docs/wiki/terraform-apply-runbook.md の「CD（GitHub Actions）」。
#
# 信頼の範囲:
#   - plan ロール: 同じリポジトリの PR と main。読み取りのみ(ReadOnlyAccess)と、
#     state・設定のシークレット・リソースのシークレット値の読み取り(refresh に要る)。
#     PR のワークフローは PR 側の内容で動くため、書き込み権限のある共同編集者は
#     このロールの権限(=state に入っている秘密を含む読み取り)を使える。既存の
#     AWS_ACCESS_KEY_ID(デプロイ用)と同じ信頼の範囲として扱う。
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

# ReadOnlyAccess に含まれないもの: シークレットの値(secret_version の refresh と、tfvars の読み込み)。
data "aws_iam_policy_document" "tf_plan_secrets" {
  statement {
    actions   = ["secretsmanager:GetSecretValue"]
    resources = ["arn:aws:secretsmanager:${var.region}:${data.aws_caller_identity.current.account_id}:secret:${var.project_name}/*"]
  }
}

resource "aws_iam_role_policy" "tf_plan_secrets" {
  name   = "read-project-secrets"
  role   = aws_iam_role.tf_plan.id
  policy = data.aws_iam_policy_document.tf_plan_secrets.json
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
