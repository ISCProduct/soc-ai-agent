locals {
  tags = {
    Project = "soc-ai-agent"
    Env     = "production"
  }

  frontend_domain = var.domain_name
  backend_domain  = "api.${var.domain_name}"

  backend_secret_arns = compact(concat(
    [module.secrets.db_secret_arn, aws_secretsmanager_secret.oauth.arn, aws_secretsmanager_secret.email.arn, aws_secretsmanager_secret.admin.arn, aws_secretsmanager_secret.openai.arn, aws_secretsmanager_secret.rag_internal.arn, aws_secretsmanager_secret.bff_internal.arn, aws_secretsmanager_secret.service_secret.arn, aws_secretsmanager_secret.redis_url.arn],
    # 法人番号API / gBizINFO(#1360)。AWS 側には既にあったがコードに無く、
    # apply すると実行ロールからこの2つの取得許可が外れ、次のタスク起動が失敗する状態だった。
    [aws_secretsmanager_secret.houjin_bangou.arn, aws_secretsmanager_secret.gbizinfo.arn],
    # EDINET API(SOCAIAGENT-726)。値は AWS 側で人が入れる（secret_version は持たない）。
    [aws_secretsmanager_secret.edinet.arn],
    var.openai_secret_arn != "" ? [var.openai_secret_arn] : [],
    var.additional_secret_arns
  ))

  backend_secrets = concat(
    [
      {
        name      = "DB_HOST"
        valueFrom = "${module.secrets.db_secret_arn}:host::"
      },
      {
        name      = "DB_PORT"
        valueFrom = "${module.secrets.db_secret_arn}:port::"
      },
      {
        name      = "DB_NAME"
        valueFrom = "${module.secrets.db_secret_arn}:dbname::"
      },
      {
        name      = "DB_USER"
        valueFrom = "${module.secrets.db_secret_arn}:username::"
      },
      {
        name      = "DB_PASSWORD"
        valueFrom = "${module.secrets.db_secret_arn}:password::"
      }
    ],
    [
      {
        name = "OPENAI_API_KEY"
        # 既定は Terraform 管理のシークレットを指す。tfvars を空にする運用(#1158)でも
        # 参照先が空文字にならないようにするため、フォールバックの向きをこうしている。
        # 外部で作った別のシークレットを使いたいときだけ openai_secret_arn を指定する。
        valueFrom = var.openai_api_key == "" && var.openai_secret_arn != "" ? var.openai_secret_arn : "${aws_secretsmanager_secret.openai.arn}:openai_api_key::"
      }
    ],
    [
      {
        name      = "GOOGLE_CLIENT_ID"
        valueFrom = "${aws_secretsmanager_secret.oauth.arn}:google_client_id::"
      },
      {
        name      = "GOOGLE_CLIENT_SECRET"
        valueFrom = "${aws_secretsmanager_secret.oauth.arn}:google_client_secret::"
      },
      {
        name      = "GITHUB_CLIENT_ID"
        valueFrom = "${aws_secretsmanager_secret.oauth.arn}:github_client_id::"
      },
      {
        name      = "GITHUB_CLIENT_SECRET"
        valueFrom = "${aws_secretsmanager_secret.oauth.arn}:github_client_secret::"
      }
    ],
    [
      {
        name      = "RESEND_API_KEY"
        valueFrom = "${aws_secretsmanager_secret.email.arn}:resend_api_key::"
      }
    ],
    [
      {
        name      = "ADMIN_SECRET"
        valueFrom = "${aws_secretsmanager_secret.admin.arn}:admin_secret::"
      },
      {
        name      = "USER_SECRET"
        valueFrom = "${aws_secretsmanager_secret.admin.arn}:user_secret::"
      },
      {
        # #1091の企業ポータル認証で本番必須(config.go:56のプレースホルダー検査で
        # 未設定ならlog.Fatalfで起動失敗する)。追加漏れで本番が起動不能になった。
        name      = "COMPANY_USER_SECRET"
        valueFrom = "${aws_secretsmanager_secret.admin.arn}:company_user_secret::"
      },
      {
        name      = "OAUTH_STATE_SECRET"
        valueFrom = "${aws_secretsmanager_secret.admin.arn}:oauth_state_secret::"
      },
      {
        name      = "TOKEN_ENCRYPTION_KEY"
        valueFrom = "${aws_secretsmanager_secret.admin.arn}:token_encryption_key::"
      }
    ],
    [
      {
        # CI(sync-whats-new 等)が X-Admin-Secret で叩くための共有シークレット(#1158)。
        # ADMIN_SECRET(管理者トークンのHMAC鍵)とは別のシークレットに分けてある。
        # 未設定でも起動はする（その場合はサービス間呼び出しが503で拒否されるだけ）。
        name      = "SERVICE_SECRET"
        valueFrom = "${aws_secretsmanager_secret.service_secret.arn}:service_secret::"
      },
      {
        name      = "RAG_INTERNAL_TOKEN"
        valueFrom = "${aws_secretsmanager_secret.rag_internal.arn}:rag_internal_token::"
      },
      {
        # frontend(BFF)が転送する X-Client-IP を信用してよいかの判定に使う(#1407)。
        # 未設定でも起動はする（その場合はIP単位の制限が従来どおりBFFの出口IPで集計される）。
        name      = "BFF_INTERNAL_TOKEN"
        valueFrom = "${aws_secretsmanager_secret.bff_internal.arn}:bff_internal_token::"
      },
      {
        # 共有 ElastiCache Serverless(TLS + RBAC)。パスワード入りの URL なので secrets で渡す(SOCAIAGENT-820 / 978)
        name = "REDIS_URL"
        # version 経由で参照し、値(Serverless の接続先)ができてからタスク定義を作る(一度の apply で起動が先行しないように)
        valueFrom = "${aws_secretsmanager_secret_version.redis_url.arn}:redis_url::"
      }
    ],
    [
      # 手で登録されたタスク定義(rev 70/71)は HOUJIN 側の ARN が壊れており
      # (/houjin-bangou-xxxx:h が欠落)、存在しないシークレットを指していた。
      # ECS は起動時に全シークレットを解決するため、次の起動で失敗する(#1371)。
      # 参照をコードで組み立てて、手作業のタイプミスが入らないようにする。
      {
        name      = "HOUJIN_BANGOU_APP_ID"
        valueFrom = "${aws_secretsmanager_secret.houjin_bangou.arn}:houjin_bangou_app_id::"
      },
      {
        name      = "GBIZINFO_API_KEY"
        valueFrom = "${aws_secretsmanager_secret.gbizinfo.arn}:gbizinfo_api_key::"
      },
      {
        name      = "EDINET_API_KEY"
        valueFrom = "${aws_secretsmanager_secret.edinet.arn}:edinet_api_key::"
      }
    ]
  )
}

# 本番未起動状態の初回構築時に見落とされていた認証系シークレット。
# staging(app_user_data.sh.tftpl)と同じくrandom_passwordで自動生成する。
# ADMIN_SECRET も本番専用の値を自動生成する(下の random_password.admin_secret)。
# 「CIから既知の値で呼べる必要がある」のは ADMIN_SECRET ではなく SERVICE_SECRET
# (soc-app/service-secret)の役目で、CIはそれを Secrets Manager から読む(#1158)。
resource "random_password" "user_secret" {
  length  = 48
  special = false
}

resource "random_password" "company_user_secret" {
  length  = 48
  special = false
}

resource "random_password" "oauth_state_secret" {
  length  = 32
  special = false
}

resource "random_id" "token_encryption_key" {
  byte_length = 32
}

# Google/GitHub OAuthクライアント認証情報(DB同様、Secrets Managerで管理しECSタスク実行ロール経由で注入)
resource "aws_secretsmanager_secret" "oauth" {
  name = "${var.project_name}/oauth"
  tags = local.tags
}

resource "aws_secretsmanager_secret_version" "oauth" {
  secret_id = aws_secretsmanager_secret.oauth.id
  secret_string = jsonencode({
    google_client_id     = var.google_client_id
    google_client_secret = var.google_client_secret
    github_client_id     = var.github_client_id
    github_client_secret = var.github_client_secret
  })

  lifecycle {
    # 値の管理をTerraformから外す(#1158)。初回作成後はSecrets Manager側の値が正。
    # これが無いと、ローカルのtfvarsに本番の平文を置き続けない限りplanが差分を出し、
    # 空文字で上書きしてしまう。外部サービス由来のキーはAWS CLI/コンソールで更新する。
    ignore_changes = [secret_string]
  }
}

# Resend(メール送信)APIキー(#756: EMAIL_PROVIDER未設定でもRESEND_API_KEYがあれば自動選択される)
resource "aws_secretsmanager_secret" "email" {
  name = "${var.project_name}/email"
  tags = local.tags
}

resource "aws_secretsmanager_secret_version" "email" {
  secret_id = aws_secretsmanager_secret.email.id
  secret_string = jsonencode({
    resend_api_key = var.resend_api_key
  })

  lifecycle {
    # 値の管理をTerraformから外す(#1158)。
    ignore_changes = [secret_string]
  }
}

# 管理者認証シークレット(sync-whats-newジョブ等、CIからのサービス間呼び出しに使用)
resource "aws_secretsmanager_secret" "admin" {
  name = "${var.project_name}/admin"
  tags = local.tags
}

# admin_secret は staging と同じ固定値を入れる運用だったが、staging の漏洩が
# そのまま本番の管理者権限になる(#1158)。未指定なら本番専用の値を自動生成する。
# CI(sync-whats-new)は Secrets Manager から読む形に変えてあるため、既知の値である必要はない。
resource "random_password" "admin_secret" {
  length  = 48
  special = false
}

resource "aws_secretsmanager_secret_version" "admin" {
  secret_id = aws_secretsmanager_secret.admin.id
  secret_string = jsonencode({
    admin_secret         = var.admin_secret != "" ? var.admin_secret : random_password.admin_secret.result
    user_secret          = random_password.user_secret.result
    company_user_secret  = random_password.company_user_secret.result
    oauth_state_secret   = random_password.oauth_state_secret.result
    token_encryption_key = random_id.token_encryption_key.hex
  })

  lifecycle {
    # 値の管理をTerraformから外す(#1158)。
    # user_secret 等の random_password は再生成されても全セッションが無効になるだけで
    # 済むが、それを意図せず引き起こさないためにも固定する。ローテーションは
    # AWS CLI で値を書き換える(docs/wiki/prod-secrets-rotation.md)。
    ignore_changes = [secret_string]
  }
}

# 法人番号API / gBizINFO のシークレット(#1360)。
#
# AWS 側には手作業で作成されており、タスク定義もこれを注入していたが、
# Terraform には定義が無かった。そのまま apply すると実行ロールの許可から
# この2つが外れ、次にタスクを起動したとき(=稼働日の朝)に失敗する状態だった。
#
# 値は Terraform で管理しない(#1158 と同じ方針)。ここでは入れ物だけを持つ。
# secret_version を作ると、既存の値を空文字で上書きしてしまう。
resource "aws_secretsmanager_secret" "houjin_bangou" {
  name = "${var.project_name}/houjin-bangou"
  # AWS 側に入っている説明をそのまま持つ。書かないと import で消える。
  description = "国税庁 法人番号システムWeb-API のアプリケーションID"
  tags        = local.tags
}

resource "aws_secretsmanager_secret" "gbizinfo" {
  name        = "${var.project_name}/gbizinfo"
  description = "gBizINFO Web-API のアクセストークン"
  tags        = local.tags
}

# EDINET API のキー(SOCAIAGENT-726)。2026-11-25 に AWS 側へ手で作成済みなので import する。
# gbizinfo と同じく secret_version は作らない（作ると入っている値を上書きしてしまう）。
import {
  to = aws_secretsmanager_secret.edinet
  id = "arn:aws:secretsmanager:ap-northeast-1:508897596159:secret:soc-app/edinet-HjqjrO"
}

resource "aws_secretsmanager_secret" "edinet" {
  name        = "${var.project_name}/edinet"
  description = "EDINET API のAPIキー"
  tags        = local.tags
}

# OpenAI APIキー(DB/OAuth同様、Secrets Managerで管理しECSタスク実行ロール経由で注入)
resource "aws_secretsmanager_secret" "openai" {
  name = "${var.project_name}/openai"
  tags = local.tags
}

resource "aws_secretsmanager_secret_version" "openai" {
  secret_id = aws_secretsmanager_secret.openai.id
  secret_string = jsonencode({
    openai_api_key = var.openai_api_key
  })

  lifecycle {
    # 値の管理をTerraformから外す(#1158)。
    ignore_changes = [secret_string]

    # openai_api_key/openai_secret_arnの両方が空のままapplyされると、OPENAI_API_KEYが
    # 空文字で本番backendが起動時にクラッシュする(過去に実際発生した障害)。
    # variable validationでのvar間参照はTerraform 1.9+が必要(このリポジトリの
    # required_version >= 1.5.0と非互換)なため、resourceのpreconditionで検証する。
    #
    # 値をSecrets Manager側で管理している環境(secret_values_managed_outside=true)では
    # tfvarsが空なのが正しい状態なので、この検査は初期構築時のみに効かせる。
    precondition {
      condition     = var.secret_values_managed_outside || var.openai_api_key != "" || var.openai_secret_arn != ""
      error_message = "openai_api_key と openai_secret_arn のいずれかを設定してください(両方空だと本番backendが起動できません)。値をSecrets Manager側で管理している場合は secret_values_managed_outside = true を設定してください。"
    }
  }
}

module "network" {
  source = "../../modules/network"

  project_name        = var.project_name
  vpc_cidr            = var.vpc_cidr
  azs                 = var.azs
  public_subnet_cidrs = var.public_subnet_cidrs
  allowed_http_cidrs  = var.allowed_http_cidrs
  enable_alb          = true
  alb_ingress_cidrs   = var.allowed_http_cidrs
  tags                = local.tags
}

module "s3" {
  source = "../../modules/s3"

  project_name  = var.project_name
  force_destroy = false
  # 面接録画をブラウザから直接 PUT する（SOCAIAGENT-830）。backend の ALLOWED_ORIGINS と同じ範囲
  cors_allowed_origins = ["https://${local.frontend_domain}", "https://*.${var.domain_name}"]
  tags                 = local.tags
}

module "rds" {
  source = "../../modules/rds"

  project_name            = var.project_name
  subnet_ids              = module.network.public_subnet_ids
  security_group_ids      = [module.network.rds_security_group_id]
  instance_class          = var.db_instance_class
  db_name                 = var.db_name
  deletion_protection     = var.rds_deletion_protection
  skip_final_snapshot     = var.rds_skip_final_snapshot
  backup_retention_period = var.rds_backup_retention_period

  # MySQL 8.0 は 2026-07-31 に RDS の標準サポートが終了し、08-01 から
  # 延長サポート($0.10/vCPU時)が課金されている。8.4 は LTS で標準サポート対象(#1277)。
  # staging で先に検証済み(8.0.46 -> 8.4.9、マイグレーション/スモークとも通過)。
  #
  # モジュールの default は "8.0" のまま。環境ごとに明示指定して、
  # 片方だけ上げられるようにしている。
  engine_version = "8.4"

  # 8.0 -> 8.4 はメジャーバージョンアップグレード。これが false だと apply が失敗する。
  allow_major_version_upgrade = true

  tags = local.tags
}

module "secrets" {
  source = "../../modules/secrets"

  project_name = var.project_name
  db_host      = module.rds.address
  db_port      = module.rds.port
  db_name      = module.rds.db_name
  db_username  = module.rds.master_username
  db_password  = module.rds.master_password
  tags         = local.tags
}

# Fargateはインスタンス/ASGを持たないため、クラスタはこの1リソースのみ
resource "aws_ecs_cluster" "this" {
  name = var.project_name

  setting {
    name  = "containerInsights"
    value = "disabled"
  }

  tags = merge(local.tags, {
    Name = var.project_name
  })
}

resource "aws_ecs_cluster_capacity_providers" "this" {
  cluster_name       = aws_ecs_cluster.this.name
  capacity_providers = ["FARGATE", "FARGATE_SPOT"]

  default_capacity_provider_strategy {
    capacity_provider = "FARGATE"
    weight            = 1
  }
}

# rag-reviewはALBで外部公開せず、backend/chromaからのみ内部で到達できればよいため、
# VPC内限定のPrivate DNS Namespace(Cloud Map)でサービスディスカバリする。
resource "aws_service_discovery_private_dns_namespace" "internal" {
  name = "internal.${var.project_name}.local"
  vpc  = module.network.vpc_id
  tags = local.tags
}

resource "aws_service_discovery_service" "rag_review" {
  name = "rag-review"

  dns_config {
    namespace_id = aws_service_discovery_private_dns_namespace.internal.id
    dns_records {
      ttl  = 10
      type = "A"
    }
    routing_policy = "MULTIVALUE"
  }

  health_check_custom_config {
    failure_threshold = 1
  }

  tags = local.tags
}

resource "aws_service_discovery_service" "chroma" {
  name = "chroma"

  dns_config {
    namespace_id = aws_service_discovery_private_dns_namespace.internal.id
    dns_records {
      ttl  = 10
      type = "A"
    }
    routing_policy = "MULTIVALUE"
  }

  health_check_custom_config {
    failure_threshold = 1
  }

  tags = local.tags
}

# 最小権限の1ホップ許可チェーン: fargate(backend/frontend) -> rag-review -> chroma -> EFS。
# rag-review/chroma/EFSはALBで公開せず、それぞれ直前のホップからのみ到達可能にする。
resource "aws_security_group" "rag_review" {
  name_prefix = "${var.project_name}-rag-review-"
  description = "Managed by Terraform"
  vpc_id      = module.network.vpc_id

  ingress {
    from_port       = 9000
    to_port         = 9000
    protocol        = "tcp"
    security_groups = [module.network.fargate_security_group_id]
  }

  egress {
    from_port   = 0
    to_port     = 0
    protocol    = "-1"
    cidr_blocks = ["0.0.0.0/0"]
  }

  tags = merge(local.tags, {
    Name = "${var.project_name}-rag-review-sg"
  })

  lifecycle {
    create_before_destroy = true
  }
}

resource "aws_security_group" "chroma_fargate" {
  name_prefix = "${var.project_name}-chroma-"
  description = "Managed by Terraform"
  vpc_id      = module.network.vpc_id

  ingress {
    from_port       = 8000
    to_port         = 8000
    protocol        = "tcp"
    security_groups = [aws_security_group.rag_review.id]
  }

  egress {
    from_port   = 0
    to_port     = 0
    protocol    = "-1"
    cidr_blocks = ["0.0.0.0/0"]
  }

  tags = merge(local.tags, {
    Name = "${var.project_name}-chroma-sg"
  })

  lifecycle {
    create_before_destroy = true
  }
}

resource "aws_security_group" "efs_chroma" {
  name_prefix = "${var.project_name}-efs-chroma-"
  description = "Managed by Terraform"
  vpc_id      = module.network.vpc_id

  ingress {
    from_port       = 2049
    to_port         = 2049
    protocol        = "tcp"
    security_groups = [aws_security_group.chroma_fargate.id]
  }

  egress {
    from_port   = 0
    to_port     = 0
    protocol    = "-1"
    cidr_blocks = ["0.0.0.0/0"]
  }

  tags = merge(local.tags, {
    Name = "${var.project_name}-efs-chroma-sg"
  })

  lifecycle {
    create_before_destroy = true
  }
}

# chroma(ベクトルDB)は独立したECS Fargateサービスとして動かす。Fargateタスクの
# ローカルストレージはタスク再起動で消えるため、EFSでエンベディングデータを永続化する。
resource "aws_efs_file_system" "chroma" {
  encrypted        = true
  throughput_mode  = "bursting"
  performance_mode = "generalPurpose"

  tags = merge(local.tags, {
    Name = "${var.project_name}-chroma"
  })
}

resource "aws_efs_mount_target" "chroma" {
  count = length(module.network.public_subnet_ids)

  file_system_id  = aws_efs_file_system.chroma.id
  subnet_id       = module.network.public_subnet_ids[count.index]
  security_groups = [aws_security_group.efs_chroma.id]
}

resource "aws_efs_access_point" "chroma" {
  file_system_id = aws_efs_file_system.chroma.id

  posix_user {
    uid = 0
    gid = 0
  }

  root_directory {
    path = "/chroma-data"
    creation_info {
      owner_uid   = 0
      owner_gid   = 0
      permissions = "0755"
    }
  }

  tags = merge(local.tags, {
    Name = "${var.project_name}-chroma"
  })
}

# rag-reviewサービス間の内部認証トークン(#1091台のRAGインフラ初回構築で導入)。
# Backend/RAGとも RAG_INTERNAL_TOKEN が一致しないとRAG側がリクエストを拒否する(fail-closed)。
resource "random_password" "rag_internal_token" {
  length  = 48
  special = false
}

resource "aws_secretsmanager_secret" "rag_internal" {
  name = "${var.project_name}/rag-internal"
  tags = local.tags
}

resource "aws_secretsmanager_secret_version" "rag_internal" {
  secret_id = aws_secretsmanager_secret.rag_internal.id
  secret_string = jsonencode({
    rag_internal_token = random_password.rag_internal_token.result
  })
}

# CI・運用からのサービス間呼び出し(X-Admin-Secret)用の共有シークレット(#1158)。
#
# ADMIN_SECRET は管理者/職員トークンのHMAC鍵で、漏れると /api/admin/* の全権限が取れる。
# 一方 CI(sync-whats-new / prod-uptime-scheduler)は更新情報の取り込みを既知の値で
# 叩く必要がある。同じ値を兼用していたため、CIが知るべき値のためにHMAC鍵の露出面まで
# 広がっていた。用途ごとに別のシークレットへ分ける。
#
# soc-app/admin へキーを足す形にはしない。あちらの secret_version には
# ignore_changes = [secret_string] が付いていて一度しか書かれないため、
# キーを足しても apply では実体に反映されない(#1158 が届かなかった原因)。
resource "random_password" "service_secret" {
  length  = 48
  special = false
}

resource "aws_secretsmanager_secret" "service_secret" {
  name = "${var.project_name}/service-secret"
  tags = local.tags
}

resource "aws_secretsmanager_secret_version" "service_secret" {
  secret_id = aws_secretsmanager_secret.service_secret.id
  secret_string = jsonencode({
    service_secret = random_password.service_secret.result
  })

  lifecycle {
    # 値の管理をTerraformから外す(#1158)。これが無いと、AWS CLI でローテーションした値を
    # 次の apply が random_password の値へ黙って巻き戻す。ローテーション手順は
    # docs/wiki/prod-secrets-rotation.md。
    ignore_changes = [secret_string]
  }
}

# frontend(BFF) -> backend の内部認証トークン(#1407)。
# backend の ALB はインターネット直結なので、X-Client-IP は誰でも送れる。
# このトークンが一致したときだけ backend が X-Client-IP を実クライアントIPとして採用し、
# IP単位のレート制限を利用者ごとに効かせる。不一致・未設定なら無視して従来の XFF 末尾を使う
# （fail-closed で拒否はしない。シークレット未配布でサイトを落とさないため）。
resource "random_password" "bff_internal_token" {
  length  = 48
  special = false
}

# CloudFront -> ALB の経路証明トークン(#1407)。
# ALB は 0.0.0.0/0 に開いており、api.${var.domain_name} から得た同じALBのIPへ
# frontend の Host/SNI で直接接続できる。この迂回経路で詐称 X-Forwarded-For を送られても
# 段数だけ見ると「CloudFront+ALBの2段」と区別が付かないため、CloudFront が付与する
# このトークンが一致したときだけ frontend が段数を信用する。
# bff_internal_token とは別値にする（CloudFront 設定側に置く値なので、漏れても
# backend の X-Client-IP 採用権限までは渡らないようにする）。
resource "random_password" "cloudfront_origin_token" {
  length  = 48
  special = false
}

resource "aws_secretsmanager_secret" "bff_internal" {
  name = "${var.project_name}/bff-internal"
  tags = local.tags
}

resource "aws_secretsmanager_secret_version" "bff_internal" {
  secret_id = aws_secretsmanager_secret.bff_internal.id
  secret_string = jsonencode({
    bff_internal_token      = random_password.bff_internal_token.result
    cloudfront_origin_token = random_password.cloudfront_origin_token.result
  })
}

# --- ドメイン紐付け（既存 Route53 ホストゾーンを使用） ---
data "aws_route53_zone" "selected" {
  name = var.domain_name
}

module "alb" {
  source = "../../modules/alb"

  project_name         = var.project_name
  vpc_id               = module.network.vpc_id
  subnet_ids           = module.network.public_subnet_ids
  security_group_id    = module.network.alb_security_group_id
  route53_zone_id      = data.aws_route53_zone.selected.zone_id
  frontend_domain_name = local.frontend_domain
  backend_domain_name  = local.backend_domain
  frontend_target_port = 3000
  backend_target_port  = 8080
  target_type          = "ip"
  # 本番反映の切り替え待機を短縮する(デプロイ頻度が高いため #運用実績)
  deregistration_delay = 10
  # 5xxの発生元を特定できるようにする。無効だった間、14日で50,997件のELB 5xxが
  # 出ていたのに誰が来ているのか分からなかった。
  enable_access_logs = true
  # 学園マルチテナント(<学園slug>.shukatsu-ai.jp)とadmin.shukatsu-ai.jp用のワイルドカードSAN
  additional_san_domains = ["*.${var.domain_name}"]
  # frontend は CloudFront 経由だけを通す。CloudFront を使わない構成では従来どおり直接 forward する
  origin_token = var.enable_error_fallback ? random_password.cloudfront_origin_token.result : ""
  tags         = local.tags
}

module "backend" {
  source = "../../modules/ecs_service_fargate"

  project_name      = var.project_name
  service_name      = "backend"
  cluster_id        = aws_ecs_cluster.this.id
  subnet_ids        = module.network.public_subnet_ids
  security_group_id = module.network.fargate_security_group_id
  assign_public_ip  = true
  container_name    = "soc-backend"
  container_image   = var.backend_image
  container_port    = 8080
  cpu               = var.backend_cpu
  memory            = var.backend_memory
  desired_count     = var.backend_desired_count
  target_group_arn  = module.alb.backend_target_group_arn
  region            = var.region
  s3_bucket_arn     = module.s3.bucket_arn
  secret_arns       = local.backend_secret_arns
  secrets           = local.backend_secrets
  # backend_secret_arns は compact() を通るため、新しいシークレットを1つ足した apply では
  # リスト長が unknown になり、モジュール側の count が plan 時に評価できない。
  # 中身が必ず1件以上あることは静的に分かっているので、ここで真偽値を渡す。
  create_secrets_policy = true
  environment = merge({
    APP_ENV = "production"
    # 工程ごとのモデルの二層化（#1526）。空なら工程ごとの既定のまま
    AI_MODEL_PREMIUM = var.ai_model_premium
    AI_MODEL_LIGHT   = var.ai_model_light
    # OpenAI 障害時の音声面接の縮退（#1833）。空なら縮退しない
    AI_FAILOVER_LOCAL_STT_URL     = var.ai_failover_local_stt_url
    AI_FAILOVER_LOCAL_LLM_URL     = var.ai_failover_local_llm_url
    AI_FAILOVER_LOCAL_LLM_MODEL   = var.ai_failover_local_llm_model
    AI_FAILOVER_LOCAL_TTS_URL     = var.ai_failover_local_tts_url
    AI_FAILOVER_LOCAL_TTS_SPEAKER = var.ai_failover_local_tts_speaker
    PROMPT_VERSION                = var.prompt_version
    AWS_REGION                    = var.region
    AWS_S3_BUCKET                 = module.s3.bucket_id
    EMAIL_PROVIDER                = "resend"
    EMAIL_FROM                    = "noreply@shukatsu-ai.jp"
    OPENAI_WEB_SEARCH_MODEL       = "gpt-4o-mini"
    OPENAI_COMPANY_SEARCH_MODEL   = "gpt-4o-mini"
    OPENAI_HINTS_MODEL            = "gpt-4o-mini"
    # 企業検索の web_search のコスト調整ノブ (#1124)。
    # 検索結果が固定トークンとして課金されるため、1コールの重さがそのままコストに効く。
    # 品質が落ちたら "high" に戻す（apply とサービス更新が必要）。
    OPENAI_WEB_SEARCH_CONTEXT_SIZE = "medium"
    # AI面接のSTT。既定は gpt-transcribe。mini にすると問題発話だけ
    # gpt-transcribe へ自動で再送する(stt_fallback.go)。
    OPENAI_WHISPER_MODEL = var.openai_whisper_model
    # gBizINFO の参照先(#1360)。実体のタスク定義に入っていたがコードに無かった。
    GBIZINFO_BASE_URL = var.gbizinfo_base_url
    # 未設定だとOAuthコールバックURLがlocalhost:8080にフォールバックし、
    # 本番でOAuthログインが機能しなくなる(実際に発生した障害)。
    BASE_URL = "https://${local.backend_domain}"
    APP_URL  = "https://${local.frontend_domain}"
    # 学園マルチテナントサブドメイン・admin.shukatsu-ai.jpからの直接アクセスを許可
    ALLOWED_ORIGINS = "https://${local.frontend_domain},https://*.${var.domain_name}"
    # REDIS_URL は認証情報を含むため environment ではなく secrets(redis_url)で渡す(SOCAIAGENT-820)
    # 本番だけ Sentry が未設定で、エラーがどこにも残っていなかった(stagingにはある)。
    # 空文字なら InitSentry が no-op になるので、未設定のままでも起動はする。
    SENTRY_DSN         = var.sentry_dsn
    SENTRY_ENVIRONMENT = "production"
    # Cloud Map(Service Discovery)経由でrag-reviewタスクへ到達する
    RAG_REVIEW_URL = "http://rag-review.${aws_service_discovery_private_dns_namespace.internal.name}:9000"
    # 企業研究AI（SOCAIAGENT-724/725）。材料の取り込みとチャットAPIを有効化。
    COMPANY_RESEARCH_INGEST_ENABLED = "true"
    COMPANY_RESEARCH_CHAT_ENABLED   = "true"
    COMPANY_RESEARCH_ONDEMAND_FILL  = "true"
    # お問い合わせ（SOCAIAGENT-895）の通知先。未設定だと受付は保存されるが運営に届かない
    CONTACT_NOTIFY_EMAILS   = var.contact_notify_emails
    TERMS_VERSION           = var.terms_version
    TERMS_BODY              = var.terms_body
    TERMS_RECONSENT_ENABLED = tostring(var.terms_reconsent_enabled)
    # AI面接の読み上げを Amazon Polly にする（SOCAIAGENT-999。OpenAI の tts-1 は 2027-01-06 に終了）。
    # 権限は下の backend_polly。Polly が失敗したら OpenAI で読み上げる
    TTS_PROVIDER = "polly"
    }, {
    for stage, version in var.prompt_versions :
    "PROMPT_VERSION_${upper(stage)}" => version
    }, {
    for stage, arms in var.prompt_ab :
    "PROMPT_AB_${upper(stage)}" => arms
  })
  tags = local.tags
}

# AI面接の読み上げ（SOCAIAGENT-999）。SynthesizeSpeech はレキシコン以外のリソースを取らないため "*"
resource "aws_iam_role_policy" "backend_polly" {
  name = "${var.project_name}-backend-polly"
  role = module.backend.task_role_name

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect   = "Allow"
      Action   = ["polly:SynthesizeSpeech"]
      Resource = "*"
    }]
  })
}

module "frontend" {
  source = "../../modules/ecs_service_fargate"

  project_name      = var.project_name
  service_name      = "frontend"
  cluster_id        = aws_ecs_cluster.this.id
  subnet_ids        = module.network.public_subnet_ids
  security_group_id = module.network.fargate_security_group_id
  assign_public_ip  = true
  container_name    = "soc-frontend"
  container_image   = var.frontend_image
  container_port    = 3000
  cpu               = var.frontend_cpu
  memory            = var.frontend_memory
  desired_count     = var.frontend_desired_count
  target_group_arn  = module.alb.frontend_target_group_arn
  region            = var.region
  environment = {
    APP_ENV = "production"
    # NEXT_PUBLIC_*はクライアントバンドルにビルド時埋め込みされるため実行時のこの値では
    # login-page.tsx等のクライアントコードには効かない(GitHub Actions側のdocker build
    # --build-argで焼き込む必要がある)。ここではサーバー側コード(middleware.tsの
    # セッションリフレッシュ等)がprocess.envを実行時に読む経路のために設定する。
    BACKEND_URL             = var.frontend_api_base_url != "" ? var.frontend_api_base_url : "https://${local.backend_domain}"
    NEXT_PUBLIC_BACKEND_URL = var.frontend_api_base_url != "" ? var.frontend_api_base_url : "https://${local.backend_domain}"
    # X-Forwarded-For のどこが実クライアントIPかは frontend の手前の段数で決まる(#1407)。
    # enable_error_fallback が有効なときだけ CloudFront が1段増える。
    TRUSTED_PROXY_HOPS = var.enable_error_fallback ? "2" : "1"
  }
  # Route Handler から backend を呼ぶときに実クライアントIPを添えるための共有トークン(#1407)。
  # backend 側と同じ値でないと X-Client-IP は無視される。
  secret_arns = [aws_secretsmanager_secret.bff_internal.arn]
  secrets = concat(
    [
      {
        name      = "BFF_INTERNAL_TOKEN"
        valueFrom = "${aws_secretsmanager_secret.bff_internal.arn}:bff_internal_token::"
      }
    ],
    # CloudFront 経由であることの証明。これを設定した環境では、一致しない
    # リクエスト(=ALB直叩き)の X-Forwarded-For を実IPとして採用しない(#1407)。
    var.enable_error_fallback ? [
      {
        name      = "CLOUDFRONT_ORIGIN_TOKEN"
        valueFrom = "${aws_secretsmanager_secret.bff_internal.arn}:cloudfront_origin_token::"
      }
    ] : []
  )
  tags = local.tags
}

module "rag_review" {
  source = "../../modules/ecs_service_fargate"

  project_name                   = var.project_name
  service_name                   = "rag-review"
  cluster_id                     = aws_ecs_cluster.this.id
  subnet_ids                     = module.network.public_subnet_ids
  security_group_id              = aws_security_group.rag_review.id
  assign_public_ip               = true
  container_name                 = "rag-review"
  container_image                = var.rag_review_image
  container_port                 = 9000
  cpu                            = var.rag_review_cpu
  memory                         = var.rag_review_memory
  desired_count                  = var.rag_review_desired_count
  service_discovery_registry_arn = aws_service_discovery_service.rag_review.arn
  enable_execute_command         = true
  region                         = var.region
  s3_bucket_arn                  = module.s3.bucket_arn
  # openai_secret_arn を使う経路では実行ロールにその ARN の取得許可が要る。
  # backend 側(local.backend_secret_arns)には入っているが、ここには無かった。
  secret_arns = compact(concat(
    [aws_secretsmanager_secret.openai.arn, aws_secretsmanager_secret.rag_internal.arn],
    var.openai_secret_arn != "" ? [var.openai_secret_arn] : [],
  ))
  # 上の compact() は未作成リソースの ARN が混ざるとリスト長ごと unknown になる。
  # 固定2件が必ず入るので、件数判定をここで明示する(module.backend と同じ理由)。
  create_secrets_policy = true
  secrets = [
    {
      name = "OPENAI_API_KEY"
      # backend 側(local.backend_secrets)と同じ向き。tfvars を空にする運用(#1158)で
      # 参照先が空文字にならないよう、既定は Terraform 管理のシークレットを指す。
      valueFrom = var.openai_api_key == "" && var.openai_secret_arn != "" ? var.openai_secret_arn : "${aws_secretsmanager_secret.openai.arn}:openai_api_key::"
    },
    {
      name      = "RAG_INTERNAL_TOKEN"
      valueFrom = "${aws_secretsmanager_secret.rag_internal.arn}:rag_internal_token::"
    }
  ]
  environment = {
    # 工程ごとのモデルの二層化（#1526）。空なら工程ごとの既定のまま
    AI_MODEL_PREMIUM         = var.ai_model_premium
    AI_MODEL_LIGHT           = var.ai_model_light
    OPENAI_ES_IMPROVE_MODEL  = var.es_improve_model
    OPENAI_ES_REVIEW_MODEL   = var.es_review_model
    OPENAI_EMBEDDING_MODEL   = "text-embedding-3-small"
    OPENAI_HINTS_MODEL       = "gpt-4o-mini"
    OPENAI_HINTS_PARSE_MODEL = "gpt-4o-mini"
    # Web検索のコスト調整ノブ (#1124)。品質が落ちたら戻す（apply が必要）
    OPENAI_WEB_SEARCH_CONTEXT_SIZE = "medium"
    OPENAI_WEB_SEARCH_MAX_QUERIES  = "4"
    # chromaは独立サービス。Cloud Map経由で名前解決する
    CHROMA_HOST = "chroma.${aws_service_discovery_private_dns_namespace.internal.name}"
    CHROMA_PORT = "8000"
    # Sentry（#1185 / SOCAIAGENT-1022）。RAG 専用の DSN が無ければ Backend と同じ DSN を使う。空なら RAG は Sentry を初期化しない。
    # APP_ENV は Sentry の environment になる。無いと本番のイベントが development に入る
    APP_ENV    = "production"
    SENTRY_DSN = var.rag_sentry_dsn != "" ? var.rag_sentry_dsn : var.sentry_dsn
  }
  container_health_check = {
    command      = ["CMD-SHELL", "python3 -c \"import urllib.request,sys; sys.exit(0 if urllib.request.urlopen('http://localhost:9000/healthz',timeout=3).status==200 else 1)\""]
    interval     = 30
    timeout      = 5
    retries      = 3
    start_period = 30
  }
  tags = local.tags
}

module "chroma" {
  source = "../../modules/ecs_service_fargate"

  project_name                   = var.project_name
  service_name                   = "chroma"
  cluster_id                     = aws_ecs_cluster.this.id
  subnet_ids                     = module.network.public_subnet_ids
  security_group_id              = aws_security_group.chroma_fargate.id
  assign_public_ip               = true
  container_name                 = "chroma"
  container_image                = "chromadb/chroma:0.6.3"
  container_port                 = 8000
  cpu                            = var.chroma_cpu
  memory                         = var.chroma_memory
  desired_count                  = var.rag_review_desired_count
  service_discovery_registry_arn = aws_service_discovery_service.chroma.arn
  enable_execute_command         = true
  region                         = var.region
  environment = {
    IS_PERSISTENT        = "TRUE"
    ANONYMIZED_TELEMETRY = "FALSE"
  }
  container_health_check = {
    command      = ["CMD-SHELL", "python3 -c \"import urllib.request,sys; sys.exit(0 if urllib.request.urlopen('http://localhost:8000/api/v1/heartbeat',timeout=3).status==200 else 1)\""]
    interval     = 30
    timeout      = 5
    retries      = 3
    start_period = 30
  }
  efs_volumes = [
    {
      name            = "chroma-data"
      file_system_id  = aws_efs_file_system.chroma.id
      file_system_arn = aws_efs_file_system.chroma.arn
      access_point_id = aws_efs_access_point.chroma.id
    }
  ]
  container_mount_points = [
    {
      sourceVolume  = "chroma-data"
      containerPath = "/chroma/chroma"
      readOnly      = false
    }
  ]
  tags = local.tags

  depends_on = [aws_efs_mount_target.chroma]
}

# backend/frontend/rag-reviewのCPU使用率に応じたオートスケーリング(上限は *_max_capacity、容量計画は docs/wiki/capacity-plan.md)。
# min_capacityの実値はuptimeスケジューラ(prod-uptime-scheduler.yml)が稼働日に応じて
# 0/1へ更新するため、desired_countと同様にignore_changesで実態を尊重する。
# ここをignoreしないと、稼働日にスケジューラがdesired_count=1にしても
# min_capacity=0のままCPUターゲット追跡が0まで縮退させ、しかもタスク0では
# CPUメトリクスが出ないため自力復帰できない(本番APIが断続的に503になる)。
resource "aws_appautoscaling_target" "backend" {
  max_capacity       = var.backend_max_capacity
  min_capacity       = var.backend_desired_count
  resource_id        = "service/${var.project_name}/backend"
  scalable_dimension = "ecs:service:DesiredCount"
  service_namespace  = "ecs"

  lifecycle {
    ignore_changes = [min_capacity]
  }

  depends_on = [module.backend]
}

resource "aws_appautoscaling_policy" "backend_cpu" {
  name               = "${var.project_name}-backend-cpu"
  policy_type        = "TargetTrackingScaling"
  resource_id        = aws_appautoscaling_target.backend.resource_id
  scalable_dimension = aws_appautoscaling_target.backend.scalable_dimension
  service_namespace  = aws_appautoscaling_target.backend.service_namespace

  target_tracking_scaling_policy_configuration {
    predefined_metric_specification {
      predefined_metric_type = "ECSServiceAverageCPUUtilization"
    }
    target_value       = 70
    scale_in_cooldown  = 300
    scale_out_cooldown = 60
  }
}

# rag-review もCPUで水平スケールさせる(SOCAIAGENT-821)。chroma は EFS 上の単一書き込み主体
# (IS_PERSISTENT) のため水平に増やさない。サイズ(chroma_cpu/chroma_memory)で受ける。
# min_capacity は backend/frontend と同じくuptimeスケジューラが 0/1 に更新するので ignore する。
# スケジューラは「スケーラブルターゲット登録済み」なら min を desired に合わせて max を引き継ぐ。
# 初期 min は 0 固定。rag_review_desired_count(既定1)を使うと、停止日に apply したとき
# min=1 の下限へ引き上げられて rag-review が起動したまま残るため。
# サービスの desired_count は module 側で ignore_changes なので、min=0 の登録は既存タスクを起動も停止もしない。
# 稼働日の min はスケジューラ(prod-uptime-scheduler.yml / prod-scale.sh)が desired に合わせる。
# min=0 のまま通常の CPU 追跡を掛けると、スケジューラが min を合わせるまでの間に 0 台へ縮退し復帰できない。
# rag-review は scale-in を止め、apply 直後も既存タスクをポリシーで 0 に落とさない（SOCAIAGENT-821）。
resource "aws_appautoscaling_target" "rag_review" {
  max_capacity       = var.rag_review_max_capacity
  min_capacity       = 0
  resource_id        = "service/${var.project_name}/rag-review"
  scalable_dimension = "ecs:service:DesiredCount"
  service_namespace  = "ecs"

  lifecycle {
    ignore_changes = [min_capacity]
  }

  depends_on = [module.rag_review]
}

resource "aws_appautoscaling_policy" "rag_review_cpu" {
  name               = "${var.project_name}-rag-review-cpu"
  policy_type        = "TargetTrackingScaling"
  resource_id        = aws_appautoscaling_target.rag_review.resource_id
  scalable_dimension = aws_appautoscaling_target.rag_review.scalable_dimension
  service_namespace  = aws_appautoscaling_target.rag_review.service_namespace

  target_tracking_scaling_policy_configuration {
    predefined_metric_specification {
      predefined_metric_type = "ECSServiceAverageCPUUtilization"
    }
    target_value       = 70
    scale_in_cooldown  = 300
    scale_out_cooldown = 60
    disable_scale_in   = true
  }
}

resource "aws_appautoscaling_target" "frontend" {
  max_capacity       = var.frontend_max_capacity
  min_capacity       = var.frontend_desired_count
  resource_id        = "service/${var.project_name}/frontend"
  scalable_dimension = "ecs:service:DesiredCount"
  service_namespace  = "ecs"

  lifecycle {
    ignore_changes = [min_capacity]
  }

  depends_on = [module.frontend]
}

resource "aws_appautoscaling_policy" "frontend_cpu" {
  name               = "${var.project_name}-frontend-cpu"
  policy_type        = "TargetTrackingScaling"
  resource_id        = aws_appautoscaling_target.frontend.resource_id
  scalable_dimension = aws_appautoscaling_target.frontend.scalable_dimension
  service_namespace  = aws_appautoscaling_target.frontend.service_namespace

  target_tracking_scaling_policy_configuration {
    predefined_metric_specification {
      predefined_metric_type = "ECSServiceAverageCPUUtilization"
    }
    target_value       = 70
    scale_in_cooldown  = 300
    scale_out_cooldown = 60
  }
}

# frontend(学園マルチテナントサブドメイン含む)は常時CloudFrontを経由させ、
# ALBが500/502/503/504を返す場合(意図的な停止desired_count=0を含む)は
# S3のOGP付き静的ページへフェイルオーバーする(enable_error_fallback)。
# backend(API)はJSONを返す前提のためHTML差し替えは不適切であり対象外、
# 引き続きALB直接エイリアスのまま。
resource "aws_route53_record" "frontend" {
  count   = var.enable_error_fallback ? 0 : 1
  zone_id = data.aws_route53_zone.selected.zone_id
  name    = local.frontend_domain
  type    = "A"

  alias {
    name                   = module.alb.alb_dns_name
    zone_id                = module.alb.alb_zone_id
    evaluate_target_health = true
  }
}

resource "aws_route53_record" "wildcard" {
  count   = var.enable_error_fallback ? 0 : 1
  zone_id = data.aws_route53_zone.selected.zone_id
  name    = "*.${var.domain_name}"
  type    = "A"

  alias {
    name                   = module.alb.alb_dns_name
    zone_id                = module.alb.alb_zone_id
    evaluate_target_health = true
  }
}

module "cloudfront_app_proxy" {
  count  = var.enable_error_fallback ? 1 : 0
  source = "../../modules/cloudfront_app_proxy"

  providers = {
    aws.us_east_1 = aws.us_east_1
  }

  project_name              = var.project_name
  env                       = "production"
  domain_name               = local.frontend_domain
  subject_alternative_names = ["*.${var.domain_name}"]
  aliases                   = [local.frontend_domain, "*.${var.domain_name}"]
  route53_zone_id           = data.aws_route53_zone.selected.zone_id
  alb_dns_name              = module.alb.alb_dns_name
  origin_token              = random_password.cloudfront_origin_token.result
  service_unavailable_html  = file("${path.module}/../../../static/service-unavailable.html")
  tags                      = local.tags
}

resource "aws_route53_record" "frontend_cloudfront" {
  count   = var.enable_error_fallback ? 1 : 0
  zone_id = data.aws_route53_zone.selected.zone_id
  name    = local.frontend_domain
  type    = "A"

  alias {
    name                   = module.cloudfront_app_proxy[0].cloudfront_domain_name
    zone_id                = module.cloudfront_app_proxy[0].cloudfront_hosted_zone_id
    evaluate_target_health = false
  }
}

# 学園マルチテナント(<学園slug>.shukatsu-ai.jp)とadmin.shukatsu-ai.jp用のワイルドカードDNS。
resource "aws_route53_record" "wildcard_cloudfront" {
  count   = var.enable_error_fallback ? 1 : 0
  zone_id = data.aws_route53_zone.selected.zone_id
  name    = "*.${var.domain_name}"
  type    = "A"

  alias {
    name                   = module.cloudfront_app_proxy[0].cloudfront_domain_name
    zone_id                = module.cloudfront_app_proxy[0].cloudfront_hosted_zone_id
    evaluate_target_health = false
  }
}

resource "aws_route53_record" "backend" {
  zone_id = data.aws_route53_zone.selected.zone_id
  name    = local.backend_domain
  type    = "A"

  alias {
    name                   = module.alb.alb_dns_name
    zone_id                = module.alb.alb_zone_id
    evaluate_target_health = true
  }
}
