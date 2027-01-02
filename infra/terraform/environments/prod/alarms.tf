# 本番の異常を人へ届ける。
#
# 2026-09 の調査時点で CloudWatch アラームは prod / staging とも 0 件だった。
# 14日間に ELB 5xx が 50,997 件出ていても誰にも通知されず、気付かれないまま
# 本番デプロイのマイグレーションも3回連続で失敗していた。
#
# 設計上の要点は「計画停止中に鳴らさない」こと。
# 本番は「指定日のみ終日起動」で、稼働していない時間の方が長い。停止中に
# 鳴るアラームを置くと、通知が無視される状態になり、結局いまと同じになる。
# そのため:
#   - treat_missing_data = "notBreaching"（データが無い＝停止中は正常扱い）
#   - 停止中でも出る ELB 5xx（ターゲット全滅の503）は対象にしない
#   - 稼働していないと発生しない指標だけを見る

resource "aws_sns_topic" "alarms" {
  name = "${var.project_name}-alarms"
  tags = local.tags
}

# メール宛先。設定しないとアラームは状態を持つだけで誰にも届かない。
# 購読はメール側で確認(Confirm)するまで有効にならない。
resource "aws_sns_topic_subscription" "alarms_email" {
  count     = var.alarm_email == "" ? 0 : 1
  topic_arn = aws_sns_topic.alarms.arn
  protocol  = "email"
  endpoint  = var.alarm_email
}

locals {
  alb_dimension = {
    LoadBalancer = replace(module.alb.alb_arn, "/^.*:loadbalancer\\//", "")
  }

  # アラームの説明に付ける対処手順（Runbook）の URL の先頭（SOCAIAGENT-1069）。
  # 節はアンカー（<a name>）で指す。アンカーを変えるときはここを参照している説明も直す。
  runbook_url = "https://github.com/ISCProduct/soc-ai-agent/blob/main/docs/wiki/incident-first-response.md"
}

# アプリが返した 5xx。ALB自身が返す503(ターゲット全滅=計画停止)とは別物で、
# こちらは稼働中にしか出ない。1件でも出たら中身を見る必要がある。
resource "aws_cloudwatch_metric_alarm" "target_5xx" {
  alarm_name          = "${var.project_name}-target-5xx"
  comparison_operator = "GreaterThanThreshold"
  evaluation_periods  = 1
  metric_name         = "HTTPCode_Target_5XX_Count"
  namespace           = "AWS/ApplicationELB"
  period              = 300
  statistic           = "Sum"
  threshold           = 5
  dimensions          = local.alb_dimension
  treat_missing_data  = "notBreaching"
  alarm_description   = "アプリが5xxを返している。計画停止中のELB 5xxとは別で、稼働中のみ発生する。Runbook: ${local.runbook_url}#target-5xx"
  alarm_actions       = [aws_sns_topic.alarms.arn]
  ok_actions          = [aws_sns_topic.alarms.arn]
  tags                = local.tags
}

# 応答が遅い。展示会中に体感で分かる前に気付くため。
# slo.md の設計どおり backend TG の p95 > 10秒が15分（5分×3回）。AI 面接の1応答 5〜7 秒は仕様なので、
# ALB 全体で3秒にすると平常時にも鳴りうる（SOCAIAGENT-1069）。
resource "aws_cloudwatch_metric_alarm" "target_latency" {
  alarm_name          = "${var.project_name}-target-latency"
  comparison_operator = "GreaterThanThreshold"
  evaluation_periods  = 3
  metric_name         = "TargetResponseTime"
  namespace           = "AWS/ApplicationELB"
  period              = 300
  extended_statistic  = "p95"
  threshold           = 10
  dimensions = merge(local.alb_dimension, {
    TargetGroup = replace(module.alb.backend_target_group_arn, "/^.*:/", "")
  })
  treat_missing_data = "notBreaching"
  alarm_description  = "backend のp95応答時間が10秒を15分超えている。Runbook: ${local.runbook_url}#target-latency"
  alarm_actions      = [aws_sns_topic.alarms.arn]
  tags               = local.tags
}

# ディスク枯渇。RDSは停止中もストレージ課金され、枯渇すると起動しても書けない。
resource "aws_cloudwatch_metric_alarm" "rds_storage" {
  alarm_name          = "${var.project_name}-rds-free-storage"
  comparison_operator = "LessThanThreshold"
  evaluation_periods  = 1
  metric_name         = "FreeStorageSpace"
  namespace           = "AWS/RDS"
  period              = 300
  statistic           = "Minimum"
  threshold           = 2147483648 # 2GiB
  dimensions          = { DBInstanceIdentifier = "${var.project_name}-mysql" }
  treat_missing_data  = "notBreaching"
  alarm_description   = "RDSの空き容量が2GiBを下回った。Runbook: ${local.runbook_url}#rds-free-storage"
  alarm_actions       = [aws_sns_topic.alarms.arn]
  tags                = local.tags
}

# 接続が枯渇すると AI 以外の機能も止まる。db.t4g.micro の max_connections は約85。
resource "aws_cloudwatch_metric_alarm" "rds_connections" {
  alarm_name          = "${var.project_name}-rds-connections"
  comparison_operator = "GreaterThanThreshold"
  evaluation_periods  = 2
  metric_name         = "DatabaseConnections"
  namespace           = "AWS/RDS"
  period              = 300
  statistic           = "Maximum"
  threshold           = 68
  dimensions          = { DBInstanceIdentifier = "${var.project_name}-mysql" }
  treat_missing_data  = "notBreaching"
  alarm_description   = "RDSの接続数が上限の8割を超えた。Runbook: ${local.runbook_url}#rds-connections"
  alarm_actions       = [aws_sns_topic.alarms.arn]
  tags                = local.tags
}

# db.t4g.micro は小さく、CPUが張り付くと一気に詰まる。
resource "aws_cloudwatch_metric_alarm" "rds_cpu" {
  alarm_name          = "${var.project_name}-rds-cpu"
  comparison_operator = "GreaterThanThreshold"
  evaluation_periods  = 2
  metric_name         = "CPUUtilization"
  namespace           = "AWS/RDS"
  period              = 300
  statistic           = "Average"
  threshold           = 80
  dimensions          = { DBInstanceIdentifier = "${var.project_name}-mysql" }
  treat_missing_data  = "notBreaching"
  alarm_description   = "RDSのCPUが80%を10分超えている。Runbook: ${local.runbook_url}#rds-cpu"
  alarm_actions       = [aws_sns_topic.alarms.arn]
  tags                = local.tags
}

# ---------------------------------------------------------------------------
# 稼働監視（SOCAIAGENT-1067）
#
# 「落ちている・起動していない・デプロイが失敗した」を拾う。上の5本はアプリが返した
# 5xx や遅延しか見ないので、ターゲットが0台・ALB 自身の 502/504 は拾えない。
#
# 計画停止中はターゲット0が正常なので、名前が soc-app-uptime- で始まるアラームは
# prod-uptime-scheduler.yml が起動完了で enable-alarm-actions、停止開始で
# disable-alarm-actions する（対象は名前の接頭辞で決まり、ワークフロー側に一覧を持たない）。
# 作成時は actions_enabled = false。apply が停止日に重なっても誤報を出さない。
# 切り替えは terraform の外で起きるので actions_enabled は ignore_changes にする。
# ---------------------------------------------------------------------------

locals {
  # prod-uptime-scheduler.yml の UPTIME_ALARM_PREFIX と一致させる。
  uptime_alarm_prefix = "${var.project_name}-uptime-"

  uptime_target_groups = {
    be = module.alb.backend_target_group_arn
    fe = module.alb.frontend_target_group_arn
  }
}

# TG 別の健全なターゲット数。0台になったらその TG 名で知らせる。
# ターゲットが登録されていないとデータが出ないことがあるので、欠損も異常として扱う
# （停止中はアクションが無効なので鳴らない）。
resource "aws_cloudwatch_metric_alarm" "uptime_healthy_hosts" {
  for_each = local.uptime_target_groups

  alarm_name          = "${local.uptime_alarm_prefix}${each.key}-healthy-hosts"
  comparison_operator = "LessThanThreshold"
  evaluation_periods  = 3
  metric_name         = "HealthyHostCount"
  namespace           = "AWS/ApplicationELB"
  period              = 60
  statistic           = "Minimum"
  threshold           = 1
  dimensions = merge(local.alb_dimension, {
    TargetGroup = replace(each.value, "/^.*:/", "")
  })
  treat_missing_data = "breaching"
  actions_enabled    = false
  alarm_description  = "${replace(each.value, "/^.*:targetgroup\\/([^/]+)\\/.*$/", "$1")} の健全なターゲットが3分続けて0台。稼働中のみ有効。Runbook: ${local.runbook_url}#site-down"
  alarm_actions      = [aws_sns_topic.alarms.arn]
  ok_actions         = [aws_sns_topic.alarms.arn]
  tags               = local.tags

  lifecycle {
    ignore_changes = [actions_enabled]
  }
}

# rag-review は ALB に載っていない（Cloud Map 経由）ので TG の指標が無い。
# ECS の CPU 指標はタスクが動いている間だけ毎分出るため、その欠損を「タスク0台」とみなす。
resource "aws_cloudwatch_metric_alarm" "uptime_rag_running" {
  alarm_name          = "${local.uptime_alarm_prefix}rag-running"
  comparison_operator = "LessThanThreshold"
  evaluation_periods  = 3
  metric_name         = "CPUUtilization"
  namespace           = "AWS/ECS"
  period              = 60
  statistic           = "SampleCount"
  threshold           = 1
  dimensions = {
    ClusterName = aws_ecs_cluster.this.name
    ServiceName = "rag-review"
  }
  treat_missing_data = "breaching"
  actions_enabled    = false
  alarm_description  = "rag-review のタスクが3分続けて0台（CPU指標が出ていない）。稼働中のみ有効。Runbook: ${local.runbook_url}#rag"
  alarm_actions      = [aws_sns_topic.alarms.arn]
  ok_actions         = [aws_sns_topic.alarms.arn]
  tags               = local.tags

  lifecycle {
    ignore_changes = [actions_enabled]
  }
}

# ALB 自身が返した 502/504（ターゲットの異常終了・タイムアウト）。
# 503 は計画停止中に ALB が返す値なので対象にしない。
resource "aws_cloudwatch_metric_alarm" "uptime_elb" {
  for_each = toset(["502", "504"])

  alarm_name          = "${local.uptime_alarm_prefix}elb-${each.key}"
  comparison_operator = "GreaterThanThreshold"
  evaluation_periods  = 1
  metric_name         = "HTTPCode_ELB_${each.key}_Count"
  namespace           = "AWS/ApplicationELB"
  period              = 300
  statistic           = "Sum"
  threshold           = 5
  dimensions          = local.alb_dimension
  treat_missing_data  = "notBreaching"
  actions_enabled     = false
  alarm_description   = "ALB が ${each.key} を5分で5件超返した。稼働中のみ有効。Runbook: ${local.runbook_url}#site-down"
  alarm_actions       = [aws_sns_topic.alarms.arn]
  ok_actions          = [aws_sns_topic.alarms.arn]
  tags                = local.tags

  lifecycle {
    ignore_changes = [actions_enabled]
  }
}

# ECS のデプロイ失敗（サーキットブレーカーによるロールバック）。停止中・稼働中を問わず知らせる。
resource "aws_cloudwatch_event_rule" "ecs_deploy_failed" {
  name        = "${var.project_name}-ecs-deploy-failed"
  description = "本番 ECS のデプロイ失敗（SERVICE_DEPLOYMENT_FAILED）を SNS へ"

  event_pattern = jsonencode({
    source        = ["aws.ecs"]
    "detail-type" = ["ECS Deployment State Change"]
    resources     = [{ prefix = "arn:aws:ecs:${var.region}:${data.aws_caller_identity.current.account_id}:service/${aws_ecs_cluster.this.name}/" }]
    detail        = { eventName = ["SERVICE_DEPLOYMENT_FAILED"] }
  })

  tags = local.tags
}

resource "aws_cloudwatch_event_target" "ecs_deploy_failed" {
  rule = aws_cloudwatch_event_rule.ecs_deploy_failed.name
  arn  = aws_sns_topic.alarms.arn

  # Discord で読める1行にする（中継 Lambda はアラーム以外の本文をそのまま載せる）。
  input_transformer {
    input_paths = {
      service = "$.resources[0]"
      reason  = "$.detail.reason"
    }
    input_template = "\"本番 ECS のデプロイが失敗しました（SERVICE_DEPLOYMENT_FAILED）。service=<service> reason=<reason> Runbook: ${local.runbook_url}#deploy-failure\""
  }
}

# トピックポリシーを置くと既定のポリシーが置き換わるので、既定と同じ「同じアカウントからの操作」を残したうえで
# EventBridge の Publish を足す（CloudWatch アラームは前者で発行している）。
resource "aws_sns_topic_policy" "alarms" {
  arn = aws_sns_topic.alarms.arn

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Sid       = "AccountOwner"
        Effect    = "Allow"
        Principal = { AWS = "*" }
        Action = [
          "SNS:GetTopicAttributes",
          "SNS:SetTopicAttributes",
          "SNS:AddPermission",
          "SNS:RemovePermission",
          "SNS:DeleteTopic",
          "SNS:Subscribe",
          "SNS:ListSubscriptionsByTopic",
          "SNS:Publish",
        ]
        Resource  = aws_sns_topic.alarms.arn
        Condition = { StringEquals = { "AWS:SourceOwner" = data.aws_caller_identity.current.account_id } }
      },
      {
        Sid       = "EventBridgeEcsDeployFailed"
        Effect    = "Allow"
        Principal = { Service = "events.amazonaws.com" }
        Action    = "sns:Publish"
        Resource  = aws_sns_topic.alarms.arn
        Condition = { ArnEquals = { "aws:SourceArn" = aws_cloudwatch_event_rule.ecs_deploy_failed.arn } }
      },
    ]
  })
}
