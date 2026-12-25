# 本番の共有 Redis（SOCAIAGENT-820）。
# SOCAIAGENT-978 で ElastiCache Serverless（Valkey）にした。#2809 のノード型（replication group）は
# 本番に一度も apply されないまま置き換えたので、定義ごと消した(作られていないので削除の apply も無い)。
# 複数 Fargate タスクでレート制限カウンタと asynq のキューを共有するため、
# 同一タスクのサイドカー redis をやめて ElastiCache を REDIS_URL の正とする。

resource "aws_security_group" "redis" {
  name        = "${var.project_name}-redis-sg"
  description = "ElastiCache Redis - backend Fargate tasks only"
  vpc_id      = module.network.vpc_id

  tags = merge(local.tags, {
    Name = "${var.project_name}-redis-sg"
  })
}

# backend タスクの SG からの 6379 だけを許可する。egress は不要(ElastiCache は発信しない)。
resource "aws_security_group_rule" "redis_from_backend" {
  type                     = "ingress"
  description              = "Redis (TLS) from backend Fargate tasks"
  from_port                = 6379
  to_port                  = 6379
  protocol                 = "tcp"
  security_group_id        = aws_security_group.redis.id
  source_security_group_id = module.network.fargate_security_group_id
}

# この VPC には private subnet が無く(RDS も public subnet 配置)、同じ subnet を使う。
# Serverless は public IP を持たず、SG も backend からのみなので外部から到達できない。

# 認証情報入りの REDIS_URL。backend タスクは environment ではなくこの secret から受け取る。
resource "aws_secretsmanager_secret" "redis_url" {
  name        = "${var.project_name}/redis-url"
  description = "共有 ElastiCache の接続 URL(認証情報入り)"
  tags        = local.tags
}

resource "aws_secretsmanager_secret_version" "redis_url" {
  secret_id = aws_secretsmanager_secret.redis_url.id
  secret_string = jsonencode({
    # Serverless(Valkey)へ切替済み(SOCAIAGENT-978)。RBAC なので URL にユーザー名が入る。
    redis_url = "rediss://${aws_elasticache_user.valkey_app.user_name}:${local.valkey_app_password}@${aws_elasticache_serverless_cache.valkey.endpoint[0].address}:${aws_elasticache_serverless_cache.valkey.endpoint[0].port}/0"
  })
}

# ---- Serverless（Valkey）: SOCAIAGENT-978 ----
# ノード型(cache.t4g.micro 1台, 東京で月 約$18)より安く(最低100MB課金で月 約$7.4)、データは複数AZに複製される。
# Serverless は AUTH トークンが使えず RBAC(ユーザーグループ)が必須。
# パラメータグループも無いので noeviction は置けない。上限に達すると TTL 付きのキーだけを LRU で消し、
# 消せなければ書き込みを OOM で拒否する(AWS 公式)。asynq のキューは TTL を持たないので黙って消えない。

# 既定ユーザーは無効にしておく(認証なしで入れる口を残さない)。
# Valkey のユーザーは no-password-required を作れない(InvalidParameterCombination)ので、
# 使わないパスワードを付けたうえで off にする(AWS 公式の既定ユーザー差し替え手順と同じ)。
resource "aws_elasticache_user" "valkey_default" {
  user_id       = "${var.project_name}-valkey-default"
  user_name     = "default"
  engine        = "valkey"
  access_string = "off -@all"
  authentication_mode {
    type      = "password"
    passwords = [random_password.valkey_default.result]
  }
  tags = local.tags
}

resource "random_password" "valkey_default" {
  length  = 48
  special = false
}

# backend が使うユーザー。asynq は Lua・pub/sub(キャンセル通知)を使うので全コマンド・全チャンネルを許す。
resource "aws_elasticache_user" "valkey_app" {
  user_id       = "${var.project_name}-valkey-app"
  user_name     = "app"
  engine        = "valkey"
  access_string = "on ~* &* +@all"
  authentication_mode {
    type = "password"
    # 新旧2つを同時に受け付ける(ElastiCache は1ユーザー最大2つ)。ローテーションで切替中の認証失敗を起こさないため。
    passwords = [random_password.valkey_app_a.result, random_password.valkey_app_b.result]
  }
  tags = local.tags
}

# ElastiCache のパスワードは 16〜128 文字。英数字のみで URL エンコード不要。
# a/b の2つをユーザーに持たせ、REDIS_URL には var.valkey_app_active の側だけを入れる。
# ローテーションは非現行側を -replace → 現行を切り替え、の順(docs/wiki/redis-jobs.md)。
resource "random_password" "valkey_app_a" {
  length  = 48
  special = false
}

# 2つにする前の1つ(valkey_app)を a として引き継ぐ。作り直すと稼働中の backend の REDIS_URL が
# 再デプロイまで認証できなくなるため(OAuth の一度きりコードやジョブキューが止まる)
moved {
  from = random_password.valkey_app
  to   = random_password.valkey_app_a
}

resource "random_password" "valkey_app_b" {
  length  = 48
  special = false
}

locals {
  valkey_app_password = var.valkey_app_active == "a" ? random_password.valkey_app_a.result : random_password.valkey_app_b.result
}

resource "aws_elasticache_user_group" "valkey" {
  user_group_id = "${var.project_name}-valkey"
  engine        = "valkey"
  user_ids      = [aws_elasticache_user.valkey_default.user_id, aws_elasticache_user.valkey_app.user_id]
  tags          = local.tags
}

resource "aws_elasticache_serverless_cache" "valkey" {
  name                 = "${var.project_name}-valkey"
  description          = "Shared Valkey for rate limit and asynq (prod)"
  engine               = "valkey"
  major_engine_version = "8"
  user_group_id        = aws_elasticache_user_group.valkey.user_group_id

  # 旧ノードと同じ subnet・SG(backend タスクの SG からの 6379 のみ)。
  subnet_ids         = module.network.public_subnet_ids
  security_group_ids = [aws_security_group.redis.id]

  # 費用の天井。実データは数MB程度の一時データなので 1GB で十分(課金は使った分、最低100MB)。
  cache_usage_limits {
    data_storage {
      maximum = 1
      unit    = "GB"
    }
    ecpu_per_second {
      maximum = 5000
    }
  }

  # 消えて困るデータは置かない(旧ノードと同じ方針)。
  snapshot_retention_limit = 0

  tags = local.tags
}

# 上限の75%で知らせる(AWS 推奨)。停止中はデータが出ないので notBreaching(alarms.tf の方針)。
resource "aws_cloudwatch_metric_alarm" "valkey_storage" {
  alarm_name          = "${var.project_name}-valkey-storage"
  alarm_description   = "Valkey の保存容量が上限(1GB)の75%を超えた。上限に達するとジョブ投入が OOM で失敗する。Runbook: ${local.runbook_url}#valkey-storage"
  namespace           = "AWS/ElastiCache"
  metric_name         = "BytesUsedForCache"
  dimensions          = { clusterId = aws_elasticache_serverless_cache.valkey.name }
  statistic           = "Maximum"
  period              = 300
  evaluation_periods  = 1
  threshold           = 750 * 1024 * 1024
  comparison_operator = "GreaterThanThreshold"
  treat_missing_data  = "notBreaching"
  alarm_actions       = [aws_sns_topic.alarms.arn]
  ok_actions          = [aws_sns_topic.alarms.arn]
  tags                = local.tags
}

# ECPU/秒の上限(5000)の75%。超えると ElastiCache が要求を絞る。
resource "aws_cloudwatch_metric_alarm" "valkey_ecpu" {
  alarm_name          = "${var.project_name}-valkey-ecpu"
  alarm_description   = "Valkey の ECPU が上限(5000/秒)の75%を超えた。上限を超えると要求が絞られる。Runbook: ${local.runbook_url}#valkey-ecpu"
  namespace           = "AWS/ElastiCache"
  metric_name         = "ElastiCacheProcessingUnits"
  dimensions          = { clusterId = aws_elasticache_serverless_cache.valkey.name }
  statistic           = "Sum"
  period              = 60
  evaluation_periods  = 5
  threshold           = 3750 * 60
  comparison_operator = "GreaterThanThreshold"
  treat_missing_data  = "notBreaching"
  alarm_actions       = [aws_sns_topic.alarms.arn]
  ok_actions          = [aws_sns_topic.alarms.arn]
  tags                = local.tags
}
