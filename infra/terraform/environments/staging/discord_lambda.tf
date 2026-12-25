# Discord Interactions Endpoint の受け口（Lambda Function URL）。
#
# 受け口を staging の backend からここへ移した。staging はデプロイ後1時間で
# 自動停止するため、本番を起動する /prod がその間使えず「アプリケーションは
# 時間内に応答しませんでした」になっていた。本番の起動/停止を指示する口が、
# 止まる環境に乗っていてはいけない。
#
# 公開は既存の staging ALB のリスナールール経由。ALB は EC2 とは独立して常時
# 稼働しているので、staging が停止していてもこの受け口は生きている。
#
# 当初は Lambda Function URL を使ったが、設定が正当でも 403
# (AccessDeniedException) から抜けられなかった。AuthType=NONE、リソースポリシーは
# FunctionURLAllowPublicAccess (Principal:*) が付いており、DNS/TLS も正常、
# 関数本体は aws lambda invoke で 401 を正しく返すことまで確認済み。URLを作り直しても
# 変わらず、CloudTrailにも拒否記録が無く、アカウント側の制限が疑われるが特定できない。
# ALB なら確実に動き、URL も変わらないためこちらを採る。
#
# コストについて:
#   - ALB は既存のものを使うため追加費用なし。URLも変わらない。
#   - Lambda は月100万リクエスト + 40万GB-秒の永久無料枠があり、想定利用
#     （Discordコマンド 月数百回）では完全に無料枠内。
#   - SSM も GitHub API もパブリックエンドポイントなので VPC には入れない。
#     VPC に入れると NAT Gateway が必要になり月$40級の固定費が発生する。
#
# staging 環境のディレクトリに置いているのは、必要な変数（discord_public_key 等）が
# ここに揃っているため。リソース自体は staging の起動状態とは独立して動く。

resource "aws_cloudwatch_log_group" "discord_lambda" {
  name              = "/aws/lambda/${var.project_name}-discord"
  retention_in_days = 14

  tags = local.tags
}

resource "aws_iam_role" "discord_lambda" {
  name = "${var.project_name}-discord-lambda-role"

  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow"
      Principal = { Service = "lambda.amazonaws.com" }
      Action    = "sts:AssumeRole"
    }]
  })

  tags = local.tags
}

resource "aws_iam_role_policy" "discord_lambda" {
  name = "${var.project_name}-discord-lambda-policy"
  role = aws_iam_role.discord_lambda.id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Sid      = "Logs"
        Effect   = "Allow"
        Action   = ["logs:CreateLogStream", "logs:PutLogEvents"]
        Resource = ["${aws_cloudwatch_log_group.discord_lambda.arn}:*"]
      },
      {
        # /prod の日付リストと手動オーバーライド、/staging の起動状態。
        # 対象パラメータは本番プロジェクト名(soc-app)固定。
        Sid    = "UptimeParameters"
        Effect = "Allow"
        Action = ["ssm:GetParameter", "ssm:PutParameter"]
        Resource = [
          "arn:aws:ssm:${var.region}:${data.aws_caller_identity.current.account_id}:parameter/soc-app/prod-uptime-dates",
          "arn:aws:ssm:${var.region}:${data.aws_caller_identity.current.account_id}:parameter/soc-app/prod-uptime-override",
          "arn:aws:ssm:${var.region}:${data.aws_caller_identity.current.account_id}:parameter/soc-app/staging-uptime",
        ]
      },
      {
        # 移行前の対応表。新しい書き込みは DynamoDB。
        # Put は、テーブル追加より先に動いている旧バイナリが /link を書けるように残す。
        Sid      = "LinkParameter"
        Effect   = "Allow"
        Action   = ["ssm:GetParameter", "ssm:PutParameter"]
        Resource = ["arn:aws:ssm:${var.region}:${data.aws_caller_identity.current.account_id}:parameter/soc-app/discord-backlog-links"]
      },
      {
        Sid    = "LinkTable"
        Effect = "Allow"
        Action = [
          "dynamodb:GetItem",
          "dynamodb:PutItem",
          "dynamodb:DeleteItem",
          "dynamodb:Scan",
          "dynamodb:TransactWriteItems",
          "dynamodb:ConditionCheckItem",
        ]
        Resource = [aws_dynamodb_table.discord_links.arn]
      },
      {
        # Bot 専用の Backlog API キー。個人のキーは読ませない (SOCAIAGENT-510)。
        Sid      = "BacklogBotSecret"
        Effect   = "Allow"
        Action   = ["secretsmanager:GetSecretValue"]
        Resource = [aws_secretsmanager_secret.discord_backlog_bot.arn]
      },
    ]
  })
}

# Discord ↔ Backlog の対応表。SSM の 4KB では約40人で止まるため、1人1項目で持つ。
# Lambda は VPC の外（このファイル先頭のコメント）なので、DynamoDB のパブリックエンドポイントを使う。
resource "aws_dynamodb_table" "discord_links" {
  name         = "${var.project_name}-discord-backlog-links"
  billing_mode = "PAY_PER_REQUEST"
  hash_key     = "pk"

  attribute {
    name = "pk"
    type = "S"
  }

  tags = local.tags
}

# 実体のバイナリは CI（deployment.yml）が update-function-code で入れる。
# terraform 実行環境に Go のクロスコンパイルを持ち込まないため、ここでは
# 関数の「箱」だけ作り、中身はプレースホルダにしておく。
data "archive_file" "discord_lambda_placeholder" {
  type        = "zip"
  output_path = "${path.module}/.terraform/discord-lambda-placeholder.zip"

  source {
    content  = "placeholder: CI が update-function-code で実体を入れる"
    filename = "bootstrap"
  }
}

resource "aws_lambda_function" "discord" {
  function_name = "${var.project_name}-discord"
  role          = aws_iam_role.discord_lambda.arn

  # provided.al2023 + arm64。Go はカスタムランタイムで動かす。
  # arm64 の方が x86 より単価が安い（無料枠内なので実質差は出ないが、揃える理由もない）。
  runtime       = "provided.al2023"
  architectures = ["arm64"]
  handler       = "bootstrap"

  filename         = data.archive_file.discord_lambda_placeholder.output_path
  source_code_hash = data.archive_file.discord_lambda_placeholder.output_base64sha256

  # Discord は3秒で諦めるが、Lambda 側で先に切ると原因がログに残らない。
  # アプリ側で 2.5 秒の打ち切りを持っているので、ここは余裕を取る。
  timeout     = 10
  memory_size = 128

  environment {
    variables = {
      DISCORD_PUBLIC_KEY      = var.discord_public_key
      DISCORD_ALLOWED_ROLE_ID = var.discord_allowed_role_id
      GITHUB_DISPATCH_TOKEN   = var.github_dispatch_token
      GITHUB_DISPATCH_REPO    = var.github_dispatch_repo
      GITHUB_PR_READ_TOKEN    = var.github_pr_read_token
      # キーそのものは置かない。個人の backlog_api_key は渡さない (SOCAIAGENT-510)。
      DISCORD_BACKLOG_BOT_SECRET_ID = aws_secretsmanager_secret.discord_backlog_bot.name

      DISCORD_REMINDER_WEBHOOK_URL = var.discord_reminder_webhook_url
      # Backlog の Webhook を Discord へ転送する口（?backlog_token= 付きの同じパス）。未設定なら無効
      BACKLOG_WEBHOOK_TOKEN       = var.backlog_webhook_token
      DISCORD_BACKLOG_WEBHOOK_URL = var.discord_backlog_webhook_url
      BACKLOG_REVIEWER_IDS        = var.backlog_reviewer_ids
      DISCORD_LINKS_TABLE         = aws_dynamodb_table.discord_links.name
      # CloudWatch アラームの SNS 通知の投稿先（alarm_relay.tf）。未設定なら SNS が来たときにエラーにする
      ALARM_DISCORD_WEBHOOK_URL = var.alarm_discord_webhook_url
    }
  }

  logging_config {
    log_format = "Text"
    log_group  = aws_cloudwatch_log_group.discord_lambda.name
  }

  # CI が入れたバイナリを terraform apply で巻き戻さない。
  lifecycle {
    ignore_changes = [filename, source_code_hash]
  }

  # 初回 apply で、値を書く前の空のシークレットを Lambda が読んでしまうのを防ぐ。
  # 入れ物(secret)への参照だけでは secret_version の順序は保証されないため明示する。
  depends_on = [
    aws_iam_role_policy.discord_lambda,
    aws_secretsmanager_secret_version.discord_backlog_bot,
  ]

  tags = local.tags
}

# ALB から Lambda を呼ぶための一式。
# ヘルスチェックは付けない（target_type=lambda では任意で、有効にすると
# 定期的に空リクエストが飛んで無駄に実行回数を消費する）。
resource "aws_lb_target_group" "discord" {
  name        = "${var.project_name}-discord-tg"
  target_type = "lambda"

  tags = local.tags
}

resource "aws_lambda_permission" "alb" {
  statement_id  = "AllowExecutionFromALB"
  action        = "lambda:InvokeFunction"
  function_name = aws_lambda_function.discord.arn
  principal     = "elasticloadbalancing.amazonaws.com"
  source_arn    = aws_lb_target_group.discord.arn
}

resource "aws_lb_target_group_attachment" "discord" {
  target_group_arn = aws_lb_target_group.discord.arn
  target_id        = aws_lambda_function.discord.arn

  # 権限が無い状態で登録するとELBが登録時の疎通確認に失敗する。
  depends_on = [aws_lambda_permission.alb]
}

# backend へのルール(priority=100)より先に評価させる。
# ALB モジュールは prod と共用しているため、モジュール側は変更せず
# staging 側からリスナーへルールだけを足している。
resource "aws_lb_listener_rule" "discord" {
  listener_arn = module.alb.https_listener_arn
  priority     = 90

  action {
    type             = "forward"
    target_group_arn = aws_lb_target_group.discord.arn
  }

  condition {
    host_header {
      values = [local.backend_domain]
    }
  }

  condition {
    path_pattern {
      values = ["/api/discord/interactions"]
    }
  }

  tags = local.tags
}

output "discord_interactions_endpoint" {
  description = "Discord Developer Portal の INTERACTIONS ENDPOINT URL に設定する値"
  value       = "https://${local.backend_domain}/api/discord/interactions"
}

# この Lambda の失敗（SOCAIAGENT-1067）。本番の起動トリガー・朝のリマインド・アラーム中継が乗っているので、
# 停止中も常時有効にする。通知はこの Lambda 自身を通るため、Lambda が完全に壊れていると届かない
# （alarm_email を併用すればメールにも届く）。
resource "aws_cloudwatch_metric_alarm" "discord_lambda_errors" {
  alarm_name          = "${var.project_name}-discord-lambda-errors"
  comparison_operator = "GreaterThanThreshold"
  evaluation_periods  = 1
  metric_name         = "Errors"
  namespace           = "AWS/Lambda"
  period              = 300
  statistic           = "Sum"
  threshold           = 0
  dimensions          = { FunctionName = aws_lambda_function.discord.function_name }
  treat_missing_data  = "notBreaching"
  alarm_description   = "Discord Lambda（本番の起動トリガー・リマインド・アラーム中継）が失敗した。ログ /aws/lambda/${var.project_name}-discord の [Scheduler] / [Reminder] / [Alarm] 行を見る。Runbook: ${local.runbook_url}#site-down"
  alarm_actions       = [aws_sns_topic.alarms.arn]
  ok_actions          = [aws_sns_topic.alarms.arn]
  tags                = local.tags
}
