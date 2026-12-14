# 本番の共有 Redis（SOCAIAGENT-820）。
# SOCAIAGENT-978 で ElastiCache Serverless（Valkey）へ移す。下の replication group（旧ノード）は
# 切替の確認が済むまで残し、別の変更で削除する。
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
# ElastiCache ノードは public IP を持たず、SG も backend からのみなので外部から到達できない。
resource "aws_elasticache_subnet_group" "redis" {
  name       = "${var.project_name}-redis"
  subnet_ids = module.network.public_subnet_ids
  tags       = local.tags
}

# asynq のキューとレート制限のキーを黙って捨てないよう noeviction(サイドカー時代と同じ方針)。
resource "aws_elasticache_parameter_group" "redis" {
  name   = "${var.project_name}-redis7"
  family = "redis7"

  parameter {
    name  = "maxmemory-policy"
    value = "noeviction"
  }

  tags = local.tags
}

resource "aws_elasticache_replication_group" "redis" {
  replication_group_id = "${var.project_name}-redis"
  description          = "Shared Redis for rate limit and asynq (prod)"

  engine               = "redis"
  engine_version       = "7.1"
  node_type            = var.redis_node_type
  port                 = 6379
  parameter_group_name = aws_elasticache_parameter_group.redis.name

  # 1ノード(レプリカ無し)。キューとカウンタは再構築可能な一時データなので、
  # コストを優先して Multi-AZ にはしない。障害時はバックエンドがフェイルオープン/channel にフォールバックする。
  num_cache_clusters         = 1
  automatic_failover_enabled = false

  subnet_group_name  = aws_elasticache_subnet_group.redis.name
  security_group_ids = [aws_security_group.redis.id]

  # 転送中の暗号化。REDIS_URL は rediss:// になる。AUTH は TLS 有効時のみ使える。
  transit_encryption_enabled = true
  auth_token                 = random_password.redis_auth.result
  # トークン変更時の動き(AWS 公式: ROTATE は新トークンを足して旧トークンも残す=新旧どちらも通る。
  # SET は ROTATE の後にだけ使え、指定した1つ(最後のトークン)だけを通す=旧トークンを消す)。
  # ここは常に ROTATE。新トークンへの切替は ROTATE で重ねてから secret・タスクを替え、
  # 旧トークンの失効(SET)は Terraform 外の CLI で行う(state の値が変わらず、次の apply で差分を出さない)。
  # 初回作成時はこの値は使われない(作成時はトークン1つ)。手順は docs/wiki/redis-jobs.md。
  #
  # apply_immediately = false でもトークン変更は待たされない: aws provider(>= 6.73)は
  # auth_token / auth_token_update_strategy の変更を、ほかの変更と別の ModifyReplicationGroup 呼び出しで
  # ApplyImmediately=true 固定で送り、replication group が available に戻るまで apply を終えない。
  auth_token_update_strategy = "ROTATE"
  at_rest_encryption_enabled = true

  # 定期スナップショットは取らない(消えて困るデータを置かない)。
  snapshot_retention_limit = 0
  # ノード種別などはメンテナンス枠で反映する。AUTH トークンの変更だけは上のとおり即時に入る。
  apply_immediately = false

  tags = local.tags
}

# AUTH トークン。ElastiCache の制約は 16〜128 文字で、@ " / と空白は使えない。
# special=false の英数字のみなので URL エンコードも不要。
# state には平文で残る(service_secret など既存の random_password と同じ扱い)。
resource "random_password" "redis_auth" {
  length  = 48
  special = false
}

# トークン入りの REDIS_URL。backend タスクは environment ではなくこの secret から受け取る。
resource "aws_secretsmanager_secret" "redis_url" {
  name        = "${var.project_name}/redis-url"
  description = "共有 ElastiCache の接続 URL(AUTH トークン入り)"
  tags        = local.tags
}

resource "aws_secretsmanager_secret_version" "redis_url" {
  secret_id = aws_secretsmanager_secret.redis_url.id
  secret_string = jsonencode({
    # Serverless(Valkey)へ切替済み(SOCAIAGENT-978)。RBAC なので URL にユーザー名が入る。
    redis_url = "rediss://${aws_elasticache_user.valkey_app.user_name}:${random_password.valkey_app.result}@${aws_elasticache_serverless_cache.valkey.endpoint[0].address}:${aws_elasticache_serverless_cache.valkey.endpoint[0].port}/0"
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
    type      = "password"
    passwords = [random_password.valkey_app.result]
  }
  tags = local.tags
}

# ElastiCache のパスワードは 16〜128 文字。英数字のみで URL エンコード不要(redis_auth と同じ扱い)。
resource "random_password" "valkey_app" {
  length  = 48
  special = false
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
  alarm_description   = "Valkey の保存容量が上限(1GB)の75%を超えた。上限に達するとジョブ投入が OOM で失敗する"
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
  alarm_description   = "Valkey の ECPU が上限(5000/秒)の75%を超えた。上限を超えると要求が絞られる"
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
