# Backend のログからエラーを数え、日次バッチの最終成功を見張る（SOCAIAGENT-1068）。
#
# 通知にはログ本文を載せない（件数だけ）。本文には個人情報が入り得るため。
# 各パターンの文言は Backend のログと揃えてある。Backend 側の文言を変えるならここも直す
# （Backend 側の該当行には「メトリクスフィルタが参照」とコメントしてある）。
#
# 適用順: Backend の成功ログ（[batch] ok）が本番に入ってから apply する。
# 逆にすると batch_stale が成功ログを一度も見ないまま 26 時間後に鳴る。

locals {
  log_metrics_namespace = "SocApp/Logs"

  # 稼働中にしか出ないエラーのログ。5分の合計が threshold 以上で鳴らす。
  log_error_filters = {
    # safego の recover、Echo の Recover ミドルウェア、ランタイムのクラッシュ
    Panic = {
      pattern     = "?\"goroutine が panic しました\" ?\"PANIC RECOVER\" ?\"panic:\""
      threshold   = 1
      description = "Backend で panic が出た"
    }
    InterviewReportFailed = {
      pattern     = "\"[Interview] Report generation failed\""
      threshold   = 1
      description = "面接レポートの生成に失敗した"
    }
    # asynq は再試行するので、1件では鳴らさない。閾値は staging の実測で調整する
    QueueTaskFailed = {
      pattern     = "\"[queue] task failed\""
      threshold   = 5
      description = "非同期ジョブの失敗が続いている（再試行中を含む）"
    }
    # 起動時に繋がらない / 呼び出しのたびにメモリへフォールバックしている
    RedisUnavailable = {
      pattern     = "?\"Redis に繋がらない\" ?\"Redis 失敗のため\""
      threshold   = 1
      description = "Backend から Redis に繋がらない"
    }
  }

  # Backend の startMaintenanceJobs で dailyBatch に渡している name と揃える。
  # 24時間周期のものだけ（短周期はログ量を増やさないため対象外）。
  daily_batches = toset([
    "user_deletion",
    "video_retention",
    "expired_tokens",
    "api_call_log_retention",
    "guest_contact_purge",
    "score_calibration",
  ])
}

resource "aws_cloudwatch_log_metric_filter" "backend_error" {
  for_each       = local.log_error_filters
  name           = "${var.project_name}-backend-${each.key}"
  log_group_name = module.backend.log_group_name
  pattern        = each.value.pattern

  metric_transformation {
    name          = each.key
    namespace     = local.log_metrics_namespace
    value         = "1"
    default_value = "0"
    unit          = "Count"
  }
}

resource "aws_cloudwatch_metric_alarm" "backend_error" {
  for_each            = local.log_error_filters
  alarm_name          = "${var.project_name}-log-${each.key}"
  comparison_operator = "GreaterThanOrEqualToThreshold"
  evaluation_periods  = 1
  metric_name         = each.key
  namespace           = local.log_metrics_namespace
  period              = 300
  statistic           = "Sum"
  threshold           = each.value.threshold
  # 停止中はログが出ない＝正常扱い
  treat_missing_data = "notBreaching"
  alarm_description  = "${each.value.description}。本文は CloudWatch Logs の ${module.backend.log_group_name} で確認する"
  alarm_actions      = [aws_sns_topic.alarms.arn]
  ok_actions         = [aws_sns_topic.alarms.arn]
  tags               = local.tags

  depends_on = [aws_cloudwatch_log_metric_filter.backend_error]
}

# 日次バッチの成功ログ {"msg":"[batch] ok","name":"<バッチ名>"} をバッチ名ごとに数える。
resource "aws_cloudwatch_log_metric_filter" "batch_ok" {
  name           = "${var.project_name}-backend-BatchOK"
  log_group_name = module.backend.log_group_name
  pattern        = "{ $.msg = \"[batch] ok\" }"

  metric_transformation {
    name      = "BatchOK"
    namespace = local.log_metrics_namespace
    value     = "1"
    unit      = "Count"
    dimensions = {
      BatchName = "$.name"
    }
  }
}

# 26時間続けて成功ログが無ければ鳴らす。1時間ごとに数え、26時間すべて 0（データ無し）のとき。
# データ無し＝成功していないので breaching。計画停止中は鳴るので、停止中は
# 起動停止の切り替え（SOCAIAGENT-1067）でアクションを止める対象に含める（アラーム名の接頭辞 batch-stale-）。
resource "aws_cloudwatch_metric_alarm" "batch_stale" {
  for_each            = local.daily_batches
  alarm_name          = "${var.project_name}-batch-stale-${each.key}"
  comparison_operator = "LessThanThreshold"
  evaluation_periods  = 26
  datapoints_to_alarm = 26
  metric_name         = "BatchOK"
  namespace           = local.log_metrics_namespace
  period              = 3600
  statistic           = "Sum"
  threshold           = 1
  dimensions = {
    BatchName = each.key
  }
  treat_missing_data = "breaching"
  alarm_description  = "日次バッチ ${each.key} の成功ログが26時間出ていない"
  alarm_actions      = [aws_sns_topic.alarms.arn]
  ok_actions         = [aws_sns_topic.alarms.arn]
  tags               = local.tags

  depends_on = [aws_cloudwatch_log_metric_filter.batch_ok]
}
