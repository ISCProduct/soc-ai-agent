# 外形監視: Route53 ヘルスチェックで https://api.<domain>/ready を外から見る（SOCAIAGENT-1067）。
#
# Route53 ヘルスチェックのメトリクス（AWS/Route53 HealthCheckStatus）は us-east-1 にしか出ないため、
# アラームと通知先の SNS トピックも us-east-1 に置く。トピックは staging の alarm_relay.tf が
# Discord 中継 Lambda に購読させる（名前が soc-app- で始まるので通知には「本番」と出る）。
#
# 費用（AWS の公開料金表 2026-12-10 版）: AWS 上のエンドポイントの基本ヘルスチェックは50本まで無料、
# HTTPS のオプションが $1.00/月。停止中もチェックは動き続ける（月額固定）。
#
# /ready は DB に ping して status だけを返す（内部情報は返さない）。

resource "aws_sns_topic" "alarms_us_east_1" {
  provider = aws.us_east_1

  name = "${var.project_name}-alarms-us-east-1"
  tags = local.tags
}

resource "aws_route53_health_check" "ready" {
  fqdn              = local.backend_domain
  port              = 443
  type              = "HTTPS"
  resource_path     = "/ready"
  request_interval  = 30
  failure_threshold = 3

  tags = merge(local.tags, { Name = "${var.project_name}-ready" })
}

resource "aws_cloudwatch_metric_alarm" "uptime_ready_check" {
  provider = aws.us_east_1

  alarm_name          = "${local.uptime_alarm_prefix}ready-check"
  comparison_operator = "LessThanThreshold"
  evaluation_periods  = 3
  metric_name         = "HealthCheckStatus"
  namespace           = "AWS/Route53"
  period              = 60
  statistic           = "Minimum"
  threshold           = 1
  dimensions          = { HealthCheckId = aws_route53_health_check.ready.id }
  treat_missing_data  = "breaching"
  # 停止中は /ready が失敗するのが正常。切り替えは prod-uptime-scheduler.yml（alarms.tf の説明を参照）。
  actions_enabled   = false
  alarm_description = "外形監視: https://${local.backend_domain}/ready が3分続けて失敗。稼働中のみ有効。Runbook: ${local.runbook_url}#site-down"
  alarm_actions     = [aws_sns_topic.alarms_us_east_1.arn]
  ok_actions        = [aws_sns_topic.alarms_us_east_1.arn]
  tags              = local.tags

  lifecycle {
    ignore_changes = [actions_enabled]
  }
}

output "alarm_topic_us_east_1_arn" {
  description = "外形監視アラームの SNS トピック（us-east-1）。staging の alarm_relay.tf が購読させる"
  value       = aws_sns_topic.alarms_us_east_1.arn
}

output "uptime_alarm_prefix" {
  description = "稼働中だけ有効にするアラームの名前の接頭辞（prod-uptime-scheduler.yml の UPTIME_ALARM_PREFIX）"
  value       = local.uptime_alarm_prefix
}
