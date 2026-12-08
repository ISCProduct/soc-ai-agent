locals {
  tags = {
    Project = "soc-ai-agent"
    Env     = "staging"
  }

  frontend_domain = "${var.staging_subdomain}.${var.domain_name}"
  backend_domain  = "${var.staging_api_subdomain}.${var.domain_name}"

  # 空なら Terraform 作成の ECR + image_tag を使う
  backend_image  = var.backend_image != "" ? var.backend_image : "${module.ecr.repository_urls["soc-backend"]}:${var.image_tag}"
  frontend_image = var.frontend_image != "" ? var.frontend_image : "${module.ecr.repository_urls["soc-frontend"]}:${var.image_tag}"
  rag_image      = var.rag_image != "" ? var.rag_image : "${module.ecr.repository_urls["soc-rag-review"]}:${var.image_tag}"

  backend_secret_arns = compact(concat(
    [module.secrets.db_secret_arn],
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
    var.openai_secret_arn != "" ? [
      {
        name      = "OPENAI_API_KEY"
        valueFrom = var.openai_secret_arn
      }
    ] : []
  )
}

module "network" {
  source = "../../modules/network"

  project_name        = var.project_name
  vpc_cidr            = var.vpc_cidr
  azs                 = var.azs
  public_subnet_cidrs = var.public_subnet_cidrs
  allowed_http_cidrs  = var.allowed_http_cidrs
  enable_ssh          = var.enable_ssh
  allowed_ssh_cidrs   = var.allowed_ssh_cidrs
  enable_alb          = true
  alb_ingress_cidrs   = var.allowed_http_cidrs
  tags                = local.tags
}

module "ecr" {
  source = "../../modules/ecr"

  repository_names     = var.ecr_repository_names
  force_delete         = var.ecr_force_delete
  lifecycle_keep_count = var.ecr_lifecycle_keep_count
  tags                 = local.tags
}

module "s3" {
  source = "../../modules/s3"

  project_name  = var.project_name
  force_destroy = true
  # 面接録画をブラウザから直接 PUT する（SOCAIAGENT-830）。backend の ALLOWED_ORIGINS と同じ範囲
  cors_allowed_origins = ["https://${local.frontend_domain}"]
  tags                 = local.tags
}

module "rds" {
  source = "../../modules/rds"

  project_name       = var.project_name
  subnet_ids         = module.network.public_subnet_ids
  security_group_ids = [module.network.rds_security_group_id]
  instance_class     = var.db_instance_class
  db_name            = var.db_name

  # MySQL 8.0 は 2026-07-31 に RDS の標準サポートが終了し、08-01 から
  # 延長サポート($0.10/vCPU時)が課金されている。8.4 は LTS で標準サポート対象(#1277)。
  #
  # モジュールの default は "8.0" のままにしてある。ここを変えると prod も
  # 同時に上がってしまうため、検証が済むまでは環境側で明示的に指定する。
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

# --- ドメイン紐付け（既存 Route53 ホストゾーンを使用） ---
data "aws_route53_zone" "selected" {
  name = var.domain_name
}

module "alb" {
  source = "../../modules/alb"

  project_name               = var.project_name
  vpc_id                     = module.network.vpc_id
  subnet_ids                 = module.network.public_subnet_ids
  security_group_id          = module.network.alb_security_group_id
  route53_zone_id            = data.aws_route53_zone.selected.zone_id
  frontend_domain_name       = local.frontend_domain
  backend_domain_name        = local.backend_domain
  frontend_target_port       = 3000
  backend_target_port        = 8080
  frontend_health_check_path = "/edge-healthz"
  target_type                = "instance"
  tags                       = local.tags
}

# ALB ターゲット全滅時用の CloudFront+S3 フェイルオーバー（任意）。
# 現行運用は nginx edge のみ。停止時は ALB 生 503 を許容する（#827）。
# ponytail: cloudfront:* IAM とコストのため enable_error_fallback=false のまま
module "error_fallback" {
  count  = var.enable_error_fallback ? 1 : 0
  source = "../../modules/error_fallback"

  providers = {
    aws.us_east_1 = aws.us_east_1
  }

  project_name             = var.project_name
  env                      = "staging"
  domain_name              = local.frontend_domain
  aliases                  = [local.frontend_domain]
  route53_zone_id          = data.aws_route53_zone.selected.zone_id
  service_unavailable_html = file("${path.module}/../../../static/service-unavailable.html")
  tags                     = local.tags
}

# --- アプリ実行用EC2（プレーンEC2 + Docker Compose） ---
# ECS on EC2(IAMロール必須)への移行は別途検討として、ECR pull・S3アクセスは
# インスタンスプロファイル経由のIAMロールで行う（#829: 旧・長期アクセスキー埋め込みから移行）。
resource "aws_iam_role" "app" {
  name = "${var.project_name}-app-role"

  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow"
      Principal = { Service = "ec2.amazonaws.com" }
      Action    = "sts:AssumeRole"
    }]
  })

  tags = local.tags
}

data "aws_caller_identity" "current" {}

# コンテナログの転送先（#1264 で staging が落ちた際、EC2に入れずログが取れず原因特定が止まったため）。
# awslogs-create-group で自動作成させると保持期間が無期限になり課金が積み上がるので、
# ここで作って retention を明示する。
resource "aws_cloudwatch_log_group" "app" {
  name              = "/ec2/${var.project_name}/app"
  retention_in_days = 14

  tags = local.tags
}

resource "aws_iam_role_policy" "app" {
  name = "${var.project_name}-app-policy"
  role = aws_iam_role.app.id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Sid      = "EcrAuth"
        Effect   = "Allow"
        Action   = ["ecr:GetAuthorizationToken"]
        Resource = "*"
      },
      {
        Sid    = "EcrPull"
        Effect = "Allow"
        Action = [
          "ecr:BatchGetImage",
          "ecr:GetDownloadUrlForLayer",
          "ecr:BatchCheckLayerAvailability",
        ]
        Resource = values(module.ecr.repository_arns)
      },
      {
        Sid    = "AppS3Access"
        Effect = "Allow"
        Action = [
          "s3:GetObject",
          "s3:PutObject",
          "s3:DeleteObject",
          "s3:ListBucket",
        ]
        Resource = [module.s3.bucket_arn, "${module.s3.bucket_arn}/*"]
      },
      {
        # Discord連携(/api/discord/interactions)から本番の「指定日終日起動」日付リストと、
        # /prod による手動オーバーライドを読み書きするための権限。
        # 対象パラメータは本番プロジェクト名(soc-app)固定。
        Sid    = "ProdUptimeSsmAccess"
        Effect = "Allow"
        Action = [
          "ssm:GetParameter",
          "ssm:PutParameter",
        ]
        Resource = [
          "arn:aws:ssm:${var.region}:${data.aws_caller_identity.current.account_id}:parameter/soc-app/prod-uptime-dates",
          "arn:aws:ssm:${var.region}:${data.aws_caller_identity.current.account_id}:parameter/soc-app/prod-uptime-override",
          # /staging state:on|off の書き込み先（#1249）
          "arn:aws:ssm:${var.region}:${data.aws_caller_identity.current.account_id}:parameter/soc-app/staging-uptime",
        ]
      },
      {
        # デプロイ手順(deployment.yml)が稼働中インスタンスの /opt/app/.env を
        # 全台同じ値へ更新するために読む(#1407 の BFF_INTERNAL_TOKEN、#1158 の SERVICE_SECRET)。
        # user_data は新規インスタンスでしか走らないため、この経路が無いと
        # 稼働中インスタンスに新しいシークレットが届かない。
        Sid      = "AppSecretsSsmRead"
        Effect   = "Allow"
        Action   = ["ssm:GetParameter"]
        Resource = [aws_ssm_parameter.bff_internal_token.arn, aws_ssm_parameter.service_secret.arn]
      },
      {
        # user_data が起動時に .env のシークレットを取得する(#1158)。
        # この2本に限定する。user_data に平文で焼く代わりの経路なので、
        # 読めるのはこのインスタンスロールだけで足りる。
        Sid      = "AppEnvSecretsRead"
        Effect   = "Allow"
        Action   = ["secretsmanager:GetSecretValue"]
        Resource = [aws_secretsmanager_secret.app_env.arn, module.secrets.db_secret_arn]
      },
      {
        # コンテナログを CloudWatch Logs へ転送する(awslogsログドライバ)。
        # 権限が無いとログ転送だけでなくコンテナ起動自体が失敗するため、
        # ロググループを作る aws_cloudwatch_log_group.app より後に評価されるよう
        # ARNを直接参照している。
        Sid    = "ContainerLogsToCloudWatch"
        Effect = "Allow"
        Action = [
          "logs:CreateLogStream",
          "logs:PutLogEvents",
        ]
        Resource = ["${aws_cloudwatch_log_group.app.arn}:*"]
      },
    ]
  })
}

resource "aws_iam_instance_profile" "app" {
  name = "${var.project_name}-app-profile"
  role = aws_iam_role.app.name
}

resource "random_password" "user_secret" {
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

# frontend(BFF) -> backend の内部認証トークン(#1407)。
# backend は このトークンが一致したときだけ BFF の X-Client-IP を実クライアントIPとして
# 採用する。staging は1ホストの docker compose で .env を共有するため、
# この1つの値が frontend/backend の両コンテナへ渡る。
resource "random_password" "bff_internal_token" {
  length  = 48
  special = false
}

# 上のトークンは staging 全インスタンスで同一でなければならない(#1407)。
# frontend は BACKEND_URL=https://<backend_domain> 経由、つまり ALB 配下の任意の
# インスタンスの backend を叩く。負荷試験で ASG が最大3台まで増えると、
# インスタンス毎にトークンを生成した場合は frontend と backend の組み合わせ次第で
# 検証に失敗し、X-Client-IP が捨てられて全利用者が frontend の出口IP1つへ再集約される。
#
# user_data(新規インスタンス)は起動時に Secrets Manager(app_env)からこの値を読み、
# 稼働中インスタンスは deployment.yml が SSM からこの値を読んで .env を更新する。
# どちらも出どころが random_password.bff_internal_token 1つなので必ず一致する。
# 型は String。SecureString にすると読み手(deployment.yml の OIDC ロール)にも
# kms:Decrypt が要り、読めなくても警告で流れる実装なので無言で古い値のまま
# 動き続ける危険がある。切り替えるなら CI 側の権限とあわせて別PRで行う。
resource "aws_ssm_parameter" "bff_internal_token" {
  name        = "/${var.project_name}/bff-internal-token"
  description = "BFF(frontend) -> backend の X-Client-IP 検証用共有トークン(#1407)"
  type        = "String"
  value       = random_password.bff_internal_token.result

  tags = local.tags
}

# CIからのサービス間呼び出し(X-Admin-Secret)用の共有シークレット(#1158)。
#
# bff_internal_token と同じ事情で、稼働中インスタンスにも配る必要がある。
# ASG は version=$Latest で Launch Template を更新しても既存インスタンスを置換しないため、
# Secrets Manager(app_env)の更新だけでは稼働中の /opt/app/.env に届かず、
# 「新規インスタンスだけ取り込みが通る」状態になる。
# 新規インスタンスは app_env から、稼働中インスタンスは deployment.yml がこのパラメータを
# 読んで .env を更新する。出どころが var.service_secret_plain 1つなので必ず一致する。
# user_data には載せない(app_env シークレットから取得する。#1158)。ここは稼働中インスタンスへ
# 配る経路専用で、読めるのは ssm:GetParameter を持つ IAM だけ。型は String
# (bff_internal_token と同じ。値の正は var.service_secret_plain)。
resource "aws_ssm_parameter" "service_secret" {
  name        = "/${var.project_name}/service-secret"
  description = "CI・運用からのサービス間呼び出し(X-Admin-Secret)用の共有シークレット(#1158)"
  type        = "String"
  value       = var.service_secret_plain

  tags = local.tags
}

# staging アプリ(.env)のシークレットの入れ物(#1158)。
#
# user_data は launch template のバージョンとして保存され、
# ec2:DescribeLaunchTemplateVersions を持つIAMユーザーなら誰でも読めるうえ、
# インスタンス上からは IMDS 経由でも読める。実際にこの経路で staging の
# ADMIN_SECRET が読め、それが本番と同値だったため本番の管理者権限が取れる状態に
# なっていた。値は user_data に載せず、インスタンスロールで起動時に取得する。
#
# 本番(environments/prod)が ECS タスク定義の valueFrom で参照しているのと
# 同じ「専用の secret + secret_version + ignore_changes」の形に揃える。
# staging は1台の docker compose で .env を共有するため、入れ物は1本にまとめる。
#
# キー名は .env の変数名の小文字。user_data 側は
# `to_entries | ascii_upcase` で .env の行へ展開するだけなので、
# 新しいシークレットを配るときはここにキーを足せば足りる。
resource "aws_secretsmanager_secret" "app_env" {
  name        = "${var.project_name}/app-env"
  description = "staging アプリ(.env)のシークレット。user_data には平文で置かない(#1158)"
  tags        = local.tags
}

resource "aws_secretsmanager_secret_version" "app_env" {
  secret_id = aws_secretsmanager_secret.app_env.id
  secret_string = jsonencode({
    # --- 外部サービス由来（tfvars から渡すしかない値） ---
    openai_api_key        = var.openai_api_key_plain
    resend_api_key        = var.resend_api_key_plain
    google_client_secret  = var.google_client_secret
    github_client_secret  = var.github_client_secret
    github_dispatch_token = var.github_dispatch_token
    houjin_bangou_app_id  = var.houjin_bangou_app_id
    gbizinfo_api_key      = var.gbizinfo_api_key
    # 空なら Backend の observability.InitSentry / RAG の sentry_sdk は初期化しない(#1185)
    sentry_dsn = var.sentry_dsn

    # 管理者トークン(X-Admin-Token)のHMAC鍵。CI には渡さない(#1158)。
    admin_secret = var.admin_secret_plain

    # CI(sync-whats-new)が staging の /api/admin/whats-new/ingest を
    # X-Admin-Secret で叩くため、ここだけは自動生成にできない。GitHub の
    # リポジトリシークレット SERVICE_SECRET と同値にし、admin_secret とも
    # 本番とも必ず別値にする(#1158)。
    service_secret = var.service_secret_plain

    # --- 自動生成（出どころは Terraform state。applyしても値は変わらない） ---
    user_secret          = random_password.user_secret.result
    oauth_state_secret   = random_password.oauth_state_secret.result
    token_encryption_key = random_id.token_encryption_key.hex
    bff_internal_token   = random_password.bff_internal_token.result
  })

  lifecycle {
    # 値の管理を Terraform から外す(#1158、本番と同じ方針)。
    # これが無いと、tfvars に平文を置き続けない限り plan が差分を出して
    # 空文字で上書きしてしまう。ローテーションは AWS CLI で行う
    # (手順は docs/wiki/prod-secrets-rotation.md と同じ)。
    ignore_changes = [secret_string]

    # 初回作成時に空のまま作ると ignore_changes で固定され、AWS CLI で
    # 書き換えるまで直らない。admin_secret が空だと管理者トークンを発行できず、
    # service_secret が空だと CI の whats-new 取り込みが通らない。
    # 値を Secrets Manager 側で管理している状態では tfvars が空なのが正しいので、
    # 本番と同じく secret_values_managed_outside で検査を外せるようにする。
    precondition {
      condition     = var.secret_values_managed_outside || (var.admin_secret_plain != "" && var.service_secret_plain != "")
      error_message = "admin_secret_plain / service_secret_plain のいずれかが空です。service_secret_plain は GitHub リポジトリシークレット SERVICE_SECRET と同じ値にしてください(admin_secret_plain とは別値)。値を Secrets Manager 側で管理している場合は secret_values_managed_outside = true を設定してください(#1158)。"
    }
  }
}

data "aws_ami" "app" {
  most_recent = true
  owners      = ["099720109477"] # Canonical

  filter {
    name   = "name"
    values = ["ubuntu/images/hvm-ssd/ubuntu-jammy-22.04-amd64-server-*"]
  }
}

resource "aws_key_pair" "app" {
  key_name   = "${var.project_name}-app"
  public_key = var.ssh_public_key
}

resource "aws_launch_template" "app" {
  name_prefix            = "${var.project_name}-app-"
  image_id               = data.aws_ami.app.id
  instance_type          = var.instance_type
  key_name               = aws_key_pair.app.key_name
  vpc_security_group_ids = [module.network.ecs_security_group_id]

  iam_instance_profile {
    name = aws_iam_instance_profile.app.name
  }

  block_device_mappings {
    device_name = "/dev/sda1"
    ebs {
      # backend/frontend/rag-review の同時 pull で 20GB は不足。
      # 30GB でも旧イメージ稼働中の pull で逼迫するため 40GB。
      volume_size = 40
      volume_type = "gp3"
    }
  }

  # trusted_proxy_hops は常に2（ALB + edge nginx）(#1407)。
  # staging の CloudFront(error_fallback) は Route53 SECONDARY の S3 静的エラーページ専用で、
  # 正常時は PRIMARY の ALB へ直接届くため成功経路には存在せず、段数に数えてはいけない。
  # 3 にすると通常の2要素XFFでは転送が無効になり、さらにクライアントが先頭へIPを1個足すと
  # その詐称値が3段目として内部トークン付きで署名され、IP単位の制限を回避できてしまう。
  user_data = base64encode(templatefile("${path.module}/app_user_data.sh.tftpl", {
    aws_region                    = var.region
    log_group_name                = aws_cloudwatch_log_group.app.name
    backend_image                 = local.backend_image
    frontend_image                = local.frontend_image
    rag_image                     = local.rag_image
    db_host                       = module.rds.address
    db_port                       = module.rds.port
    db_name                       = module.rds.db_name
    db_user                       = module.rds.master_username
    s3_bucket                     = module.s3.bucket_id
    gbizinfo_base_url             = var.gbizinfo_base_url
    openai_model                  = var.openai_model
    ai_model_premium              = var.ai_model_premium
    ai_model_light                = var.ai_model_light
    es_improve_model              = var.es_improve_model
    ai_failover_local_stt_url     = var.ai_failover_local_stt_url
    ai_failover_local_llm_url     = var.ai_failover_local_llm_url
    ai_failover_local_llm_model   = var.ai_failover_local_llm_model
    ai_failover_local_tts_url     = var.ai_failover_local_tts_url
    ai_failover_local_tts_speaker = var.ai_failover_local_tts_speaker
    prompt_version                = var.prompt_version
    prompt_versions               = var.prompt_versions
    prompt_ab                     = var.prompt_ab
    google_client_id              = var.google_client_id
    github_client_id              = var.github_client_id
    backend_domain                = local.backend_domain
    frontend_domain               = local.frontend_domain
    openai_whisper_model          = var.openai_whisper_model
    discord_public_key            = var.discord_public_key
    discord_allowed_role_id       = var.discord_allowed_role_id
    github_dispatch_repo          = var.github_dispatch_repo
    trusted_proxy_hops            = "2"

    # シークレットは値ではなく「取得先」だけを渡す(#1158)。
    # ここに値を書くと launch template のバージョンへ平文で残り、
    # ec2:DescribeLaunchTemplateVersions だけで読めてしまう。
    # DB_PASSWORD の正本は random_password(modules/rds) で、その値は
    # 既に module.secrets の <project>/db に入っているのでそれを読む。
    app_env_secret_id        = aws_secretsmanager_secret.app_env.arn
    db_secret_id             = module.secrets.db_secret_arn
    edge_nginx_conf          = file("${path.module}/../../../nginx/staging-edge.conf")
    service_unavailable_html = file("${path.module}/../../../static/service-unavailable.html")
    service_starting_html    = file("${path.module}/../../../static/service-starting.html")
  }))

  tag_specifications {
    resource_type = "instance"
    tags          = merge(local.tags, { Name = "${var.project_name}-app" })
  }

  tags = local.tags

  # 初回 apply で、値を書く前の空のシークレットをインスタンスが読んでしまうと
  # user_data が止まってインスタンスが起動しない。入れ物(secret)への参照だけでは
  # secret_version の順序は保証されないため明示する。
  depends_on = [aws_secretsmanager_secret_version.app_env]
}

# 平常時は最小構成(desired=min=1)、負荷試験時にCPU使用率でオートスケールする。
#
# health_check_type = ELB (#828)。
# EC2 のままだと、インスタンスが生きていればアプリのコンテナが落ちていても
# 置換されず、復帰しない障害で手動介入が要る。
#
# ただしデプロイ中はヘルスチェックによる置換を止めること。
# staging のデプロイは稼働中インスタンス上で
#   docker compose pull → down → migrate → up -d
# を行い、アプリが短時間停止する(ディスクの空きが少ないときは
# down → system prune -af → pull → up -d で数分間)。インスタンスは既に InService なので
# health_check_grace_period は効かず、ALB は 30秒(interval 10s × unhealthy 3回)で
# unhealthy と判定する。そのままだと毎回のデプロイでインスタンスが置換され、
# デプロイ自体が壊れる。
# deployment.yml が ReplaceUnhealthy をデプロイ中だけ停止している。
resource "aws_autoscaling_group" "app" {
  name                = "${var.project_name}-app"
  vpc_zone_identifier = module.network.public_subnet_ids
  min_size            = var.asg_min_size
  max_size            = var.asg_max_size
  desired_capacity    = var.asg_desired_capacity
  health_check_type   = "ELB"
  # 起動直後はコンテナのpull/起動に時間がかかる。短いと起動途中で置換され続ける。
  health_check_grace_period = 600

  # "$Latest" はこの指定自体が変化しないため、user_data を変えて新しい LT 版を作っても
  # ASG のリソース差分にならず instance refresh は走らない（＝稼働中インスタンスの
  # /opt/app/.env は古いまま）。ここを latest_version にすると apply の度に
  # ローリング置換が走り、stagingが数分落ちる。
  # そのため .env の追記は deployment.yml のデプロイ手順で行う（#1407）。
  launch_template {
    id      = aws_launch_template.app.id
    version = "$Latest"
  }

  target_group_arns = [
    module.alb.backend_target_group_arn,
    module.alb.frontend_target_group_arn,
  ]

  instance_refresh {
    strategy = "Rolling"
  }

  # デプロイ後1時間で自動停止/次回デプロイ時に自動起動する運用のため、
  # CIが変更するdesired_capacityをterraform applyで巻き戻さない。
  #
  # min_size も除外する。ASGは desired < min を受け付けないため、
  # /staging state:off は min も 0 にする（staging-uptime-scheduler.yml）。
  # min を除外しないと、次の terraform apply で min=1 に戻り、
  # 停止したはずのステージングが黙って起動する（#1249）。
  lifecycle {
    ignore_changes = [desired_capacity, min_size]
  }

  tag {
    key                 = "Name"
    value               = "${var.project_name}-app"
    propagate_at_launch = true
  }
  tag {
    key                 = "Project"
    value               = local.tags.Project
    propagate_at_launch = true
  }
  tag {
    key                 = "Env"
    value               = local.tags.Env
    propagate_at_launch = true
  }
}

resource "aws_autoscaling_policy" "cpu_target_tracking" {
  name                   = "${var.project_name}-cpu-target-tracking"
  autoscaling_group_name = aws_autoscaling_group.app.name
  policy_type            = "TargetTrackingScaling"

  target_tracking_configuration {
    predefined_metric_specification {
      predefined_metric_type = "ASGAverageCPUUtilization"
    }
    target_value = var.asg_target_cpu_percent
  }
}

resource "aws_security_group_rule" "app_backend_from_alb" {
  type                     = "ingress"
  description              = "ALB to backend (plain EC2, no ECS)"
  from_port                = 8080
  to_port                  = 8080
  protocol                 = "tcp"
  security_group_id        = module.network.ecs_security_group_id
  source_security_group_id = module.network.alb_security_group_id
}

resource "aws_security_group_rule" "app_frontend_from_alb" {
  type                     = "ingress"
  description              = "ALB to frontend (plain EC2, no ECS)"
  from_port                = 3000
  to_port                  = 3000
  protocol                 = "tcp"
  security_group_id        = module.network.ecs_security_group_id
  source_security_group_id = module.network.alb_security_group_id
}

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

# enable_error_fallback=true: ALB → CloudFront(S3) フェイルオーバー
resource "aws_route53_record" "frontend_primary" {
  count   = var.enable_error_fallback ? 1 : 0
  zone_id = data.aws_route53_zone.selected.zone_id
  name    = local.frontend_domain
  type    = "A"

  set_identifier = "primary"

  failover_routing_policy {
    type = "PRIMARY"
  }

  alias {
    name                   = module.alb.alb_dns_name
    zone_id                = module.alb.alb_zone_id
    evaluate_target_health = true
  }
}

resource "aws_route53_record" "frontend_secondary" {
  count   = var.enable_error_fallback ? 1 : 0
  zone_id = data.aws_route53_zone.selected.zone_id
  name    = local.frontend_domain
  type    = "A"

  set_identifier = "secondary"

  failover_routing_policy {
    type = "SECONDARY"
  }

  alias {
    name                   = module.error_fallback[0].cloudfront_domain_name
    zone_id                = module.error_fallback[0].cloudfront_hosted_zone_id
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
