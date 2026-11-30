# 本番の共有 Redis（SOCAIAGENT-820）。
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
  # ローテーション時は SET(新旧どちらも通す) → ROTATE(新のみ)の2段階で切る(docs/wiki/redis-jobs.md)。
  auth_token_update_strategy = "ROTATE"
  at_rest_encryption_enabled = true

  # 定期スナップショットは取らない(消えて困るデータを置かない)。
  snapshot_retention_limit = 0
  apply_immediately        = false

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
    redis_url = "rediss://:${random_password.redis_auth.result}@${aws_elasticache_replication_group.redis.primary_endpoint_address}:6379/0"
  })
}
