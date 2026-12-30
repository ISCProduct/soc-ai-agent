# CloudWatch アラームの通知を Discord へ届ける（SOCAIAGENT-1066）。
#
# SNS（本番 soc-app-alarms / staging soc-stg-alarms）→ Lambda soc-stg-discord → Discord Webhook。
# AWS Chatbot は Discord 非対応で、SNS から Discord の Webhook へ直接の HTTPS 購読もできないため Lambda で組み直す。
# 本番用の Discord Lambda はまだ無いので、本番の起動判定も担っている staging の Lambda に寄せる
# （prod_uptime_scheduler.tf と同じ「staging に置く」構成）。同一アカウント・同一リージョンなので
# クロスアカウントの設定は不要。
#
# 適用順: Lambda のコード（SNS の受け口）を develop へ入れて CI が update-function-code した後に apply する。
# 先に購読を作ると、旧コードが SNS イベントを ALB リクエストとして解釈して 400 を返すだけで届かない。

locals {
  # 本番トピックは本番の state にある。変数が空なら命名規則（soc-app-alarms）から組み立てる。
  prod_alarm_topic_arn = var.prod_alarm_topic_arn != "" ? var.prod_alarm_topic_arn : "arn:aws:sns:${var.region}:${data.aws_caller_identity.current.account_id}:soc-app-alarms"

  alarm_topics = {
    staging = aws_sns_topic.alarms.arn
    prod    = local.prod_alarm_topic_arn
    # 本番の外形監視（Route53 のメトリクスは us-east-1 にしか出ない。prod/uptime_checks.tf）。
    # 本番側で先にトピックを作ってから apply する（無いトピックは購読できない）。
    prod_us_east_1 = "arn:aws:sns:us-east-1:${data.aws_caller_identity.current.account_id}:soc-app-alarms-us-east-1"
  }
}

# source_arn をトピックに限定し、他の SNS からは呼ばせない。
resource "aws_lambda_permission" "alarm_sns" {
  for_each = local.alarm_topics

  statement_id  = "AllowExecutionFromSNS-${each.key}"
  action        = "lambda:InvokeFunction"
  function_name = aws_lambda_function.discord.function_name
  principal     = "sns.amazonaws.com"
  source_arn    = each.value
}

resource "aws_sns_topic_subscription" "alarm_discord" {
  # provider は for_each の要素ごとに変えられないため、us-east-1 のトピックは下で別に購読する。
  for_each = { for k, v in local.alarm_topics : k => v if k != "prod_us_east_1" }

  topic_arn = each.value
  protocol  = "lambda"
  endpoint  = aws_lambda_function.discord.arn

  depends_on = [aws_lambda_permission.alarm_sns]
}

# SNS の Subscribe はトピックのリージョンで呼ぶ必要がある。外形監視のトピックだけ us-east-1。
# Lambda の呼び出し許可（aws_lambda_permission.alarm_sns）は Lambda のある東京のままでよい。
resource "aws_sns_topic_subscription" "alarm_discord_us_east_1" {
  provider = aws.us_east_1

  topic_arn = local.alarm_topics["prod_us_east_1"]
  protocol  = "lambda"
  endpoint  = aws_lambda_function.discord.arn

  depends_on = [aws_lambda_permission.alarm_sns]
}
