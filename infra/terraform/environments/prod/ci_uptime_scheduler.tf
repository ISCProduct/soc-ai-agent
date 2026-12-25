# 稼働時間制御のワークフロー専用の GitHub OIDC ロール(SOCAIAGENT-1086)。
#   - prod-uptime-scheduler.yml    -> gha-prod-uptime    (Environment `production`)
#   - staging-uptime-scheduler.yml -> gha-staging-uptime (Environment `staging`)
# ワークフローが environment を使うと OIDC の sub は environment 形式になるため、ブランチではなく
# environment で信頼を絞る。OIDC プロバイダは ci_terraform.tf のものを使う。
# 許可はワークフローが呼ぶ API だけ。API を足したらここにも足す(足さないと AccessDenied で
# 起動・停止が止まる)。ワークフローの切り替え(role-to-assume)は apply 後の別 PR で行う。

locals {
  uptime_account_id = data.aws_caller_identity.current.account_id

  # staging の名前はワークフローの既定値(vars.STAGING_ASG_NAME / STAGING_DB_ID)に合わせる。
  staging_uptime_asg_name = "soc-stg-app"
  staging_uptime_db_id    = "soc-stg-mysql"
}

data "aws_iam_policy_document" "gha_uptime_trust" {
  for_each = toset(["production", "staging"])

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
      values   = ["repo:${var.github_repository}:environment:${each.key}"]
    }
  }
}

# ---- 本番 ----

resource "aws_iam_role" "gha_prod_uptime" {
  name                 = "${var.project_name}-gha-prod-uptime"
  assume_role_policy   = data.aws_iam_policy_document.gha_uptime_trust["production"].json
  max_session_duration = 3600
  tags                 = local.tags
}

data "aws_iam_policy_document" "gha_prod_uptime" {
  # 日付リストと手動オーバーライド(Discord の /prod-uptime・/prod が書く)
  statement {
    sid     = "ReadUptimeParameters"
    actions = ["ssm:GetParameter"]
    resources = [
      "arn:aws:ssm:${var.region}:${local.uptime_account_id}:parameter/${var.project_name}/prod-uptime-dates",
      "arn:aws:ssm:${var.region}:${local.uptime_account_id}:parameter/${var.project_name}/prod-uptime-override",
    ]
  }

  statement {
    sid       = "StartStopDatabase"
    actions   = ["rds:DescribeDBInstances", "rds:StartDBInstance", "rds:StopDBInstance"]
    resources = ["arn:aws:rds:${var.region}:${local.uptime_account_id}:db:${var.project_name}-mysql"]
  }

  # desired_count の更新。RegisterScalableTarget(既存ターゲットの min 更新)も ECS の
  # DescribeServices / UpdateService を要求する。
  statement {
    sid       = "ScaleServices"
    actions   = ["ecs:DescribeServices", "ecs:UpdateService"]
    resources = ["arn:aws:ecs:${var.region}:${local.uptime_account_id}:service/${var.project_name}/*"]
  }

  # DescribeScalableTargets はリソース単位の制限ができない
  statement {
    sid       = "DescribeScalableTargets"
    actions   = ["application-autoscaling:DescribeScalableTargets"]
    resources = ["*"]
  }
  # scalable-target の ARN は名前ではなくランダムな ID なので、アカウント・リージョンまでで絞る
  statement {
    sid       = "UpdateScalableTargetMin"
    actions   = ["application-autoscaling:RegisterScalableTarget"]
    resources = ["arn:aws:application-autoscaling:${var.region}:${local.uptime_account_id}:scalable-target/*"]
  }

  # whats-new 取り込みで Backend を呼ぶための鍵
  statement {
    sid       = "ReadServiceSecret"
    actions   = ["secretsmanager:GetSecretValue"]
    resources = ["arn:aws:secretsmanager:${var.region}:${local.uptime_account_id}:secret:${var.project_name}/service-secret-??????"]
  }

  # 稼働中だけ有効な監視アラームの切り替え(SOCAIAGENT-1067)。外形監視は us-east-1 にあるので
  # リージョンは限定しない。DescribeAlarms は接頭辞で一覧するため対象を名前で絞れない(読み取りのみ)。
  statement {
    sid       = "DescribeAlarms"
    actions   = ["cloudwatch:DescribeAlarms"]
    resources = ["*"]
  }
  statement {
    sid       = "ToggleUptimeAlarms"
    actions   = ["cloudwatch:EnableAlarmActions", "cloudwatch:DisableAlarmActions", "cloudwatch:SetAlarmState"]
    resources = ["arn:aws:cloudwatch:*:${local.uptime_account_id}:alarm:${var.project_name}-uptime-*"]
  }
}

resource "aws_iam_role_policy" "gha_prod_uptime" {
  name   = "prod-uptime-scheduler"
  role   = aws_iam_role.gha_prod_uptime.id
  policy = data.aws_iam_policy_document.gha_prod_uptime.json
}

# ---- staging(同じアカウント) ----

resource "aws_iam_role" "gha_staging_uptime" {
  name                 = "${var.project_name}-gha-staging-uptime"
  assume_role_policy   = data.aws_iam_policy_document.gha_uptime_trust["staging"].json
  max_session_duration = 3600
  tags                 = local.tags
}

data "aws_iam_policy_document" "gha_staging_uptime" {
  # Backend が書くパラメータ名は /soc-app/ 固定(ワークフローの PARAM と同じ)
  statement {
    sid       = "ReadUptimeParameter"
    actions   = ["ssm:GetParameter"]
    resources = ["arn:aws:ssm:${var.region}:${local.uptime_account_id}:parameter/soc-app/staging-uptime"]
  }

  # DescribeAutoScalingGroups はリソース単位の制限ができない
  statement {
    sid       = "DescribeAsg"
    actions   = ["autoscaling:DescribeAutoScalingGroups"]
    resources = ["*"]
  }
  statement {
    sid       = "ScaleAsg"
    actions   = ["autoscaling:UpdateAutoScalingGroup"]
    resources = ["arn:aws:autoscaling:${var.region}:${local.uptime_account_id}:autoScalingGroup:*:autoScalingGroupName/${local.staging_uptime_asg_name}"]
  }

  statement {
    sid       = "StartStopDatabase"
    actions   = ["rds:DescribeDBInstances", "rds:StartDBInstance", "rds:StopDBInstance"]
    resources = ["arn:aws:rds:${var.region}:${local.uptime_account_id}:db:${local.staging_uptime_db_id}"]
  }
}

resource "aws_iam_role_policy" "gha_staging_uptime" {
  name   = "staging-uptime-scheduler"
  role   = aws_iam_role.gha_staging_uptime.id
  policy = data.aws_iam_policy_document.gha_staging_uptime.json
}
