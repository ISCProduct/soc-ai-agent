variable "region" {
  type    = string
  default = "ap-northeast-1"
}

variable "project_name" {
  type    = string
  default = "soc-app"
}

variable "vpc_cidr" {
  type    = string
  default = "10.20.0.0/16"
}

variable "azs" {
  type    = list(string)
  default = ["ap-northeast-1a", "ap-northeast-1c"]
}

variable "public_subnet_cidrs" {
  type    = list(string)
  default = ["10.20.1.0/24", "10.20.2.0/24"]
}

variable "allowed_http_cidrs" {
  type        = list(string)
  description = "ALBの80/443へアクセスを許可するCIDR。可能なら制限すること"
  default     = ["0.0.0.0/0"]
}

# 本番は既定停止（指定起動）方針: docs/architecture/infra-decision-oci-stg-aws-prod.md 参照。
# Fargateはタスク稼働時間分のみ課金されるため、既定 desired_count=0（完全停止）。
# 起動する際は tfvars か -var で 1 以上に上げて apply する。
variable "backend_desired_count" {
  type    = number
  default = 0
}

variable "frontend_desired_count" {
  type    = number
  default = 0
}

variable "rag_review_desired_count" {
  # RAG(履歴書レビュー/ES添削)はbackendの同期依存であり、0だと稼働日でも機能が落ちる。
  # 実際の増減は prod-uptime-scheduler.yml が担う(モジュール側で desired_count は ignore_changes)。
  type    = number
  default = 1
}

variable "backend_cpu" {
  type        = number
  description = "Fargateの有効な組み合わせに従うこと（例: 256/512/1024）"
  # 履歴書OCR(PaddleOCR)は子プロセス単体で約700MB。256/512 だと OOM で
  # "ocr failed: signal: killed" になる（2026-11-30 本番で再発）。
  default = 512
}

variable "backend_memory" {
  type = number
  # 上記 OCR 用。反映には terraform apply のあと、次の本番デプロイ
  # （image 差し替えが最新リビジョンを拾う）かサービスの強制再デプロイが必要。
  default = 2048
}

variable "frontend_cpu" {
  type    = number
  default = 256
}

variable "frontend_memory" {
  type    = number
  default = 512
}

variable "rag_review_cpu" {
  type    = number
  default = 256
}

variable "rag_review_memory" {
  type    = number
  default = 512
}

# 水平スケールの上限(SOCAIAGENT-821)。上限を上げても平常時の課金は増えない
# (CPU 70% 超でだけ増える)。算出根拠は docs/wiki/capacity-plan.md。
variable "backend_max_capacity" {
  type    = number
  default = 6
}

variable "frontend_max_capacity" {
  type    = number
  default = 4
}

variable "rag_review_max_capacity" {
  type    = number
  default = 3
}

# chroma は単一書き込み主体のため台数ではなくサイズで受ける。
# 反映にはサービスの強制再デプロイが要る(サービス側で task_definition を ignore している)。
variable "chroma_cpu" {
  type    = number
  default = 512
}

variable "chroma_memory" {
  type    = number
  default = 1024
}

variable "db_instance_class" {
  type    = string
  default = "db.t4g.micro"
}

variable "db_name" {
  type    = string
  default = "app_db"
}

variable "rds_deletion_protection" {
  type    = bool
  default = true
}

variable "rds_skip_final_snapshot" {
  type    = bool
  default = false
}

variable "rds_backup_retention_period" {
  type    = number
  default = 7
}

variable "backend_image" {
  type        = string
  description = "ECR image URI for backend (tag included)"
}

variable "frontend_image" {
  type        = string
  description = "ECR image URI for frontend (tag included)"
}

variable "rag_review_image" {
  type        = string
  description = "ECR image URI for rag-review (tag included)"
}

variable "openai_secret_arn" {
  type        = string
  description = "既存のSecrets Manager ARNを使う場合(openai_api_key未指定時のフォールバック)"
  default     = ""
}

variable "openai_api_key" {
  type        = string
  description = "OpenAI APIキー(平文)。指定するとTerraform管理のSecrets Manager経由でOPENAI_API_KEYとして注入される"
  sensitive   = true
  default     = ""
}

variable "prompt_version" {
  type        = string
  description = "後方互換の共通プロンプト版ラベル。本文を変更するリリースと同時に更新する"
  default     = "v2"

  # アプリ側の promptVersionPattern と揃える。
  validation {
    condition     = can(regex("^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$", var.prompt_version))
    error_message = "prompt_version は英数字で始まり、英数字・.・_・- のみの最大64文字で指定してください。"
  }
}

variable "prompt_versions" {
  type        = map(string)
  description = "工程別プロンプト版ラベル。本文を変更するリリースと同時に更新する"
  default     = {}

  # キーの誤字は環境変数名がずれて黙って無視されるので、4工程に限定する。
  validation {
    condition = alltrue([
      for stage, version in var.prompt_versions :
      contains(["question_generation", "score_evaluation", "matching_reason", "company_extraction"], stage)
      && can(regex("^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$", version))
    ])
    error_message = "prompt_versions のキーは question_generation / score_evaluation / matching_reason / company_extraction のいずれかで、値は prompt_version と同じ形式にしてください。"
  }
}

variable "prompt_ab" {
  type        = map(string)
  description = "工程別のプロンプト A/B 割当（例: { score_evaluation = \"v2:50,v3:50\" }）。候補の本文を登録した版だけが有効（#1976）"
  default     = {}

  # キーの誤字は環境変数名がずれて黙って無視されるので、A/B に対応した3工程に限定する。
  validation {
    condition = alltrue([
      for stage, arms in var.prompt_ab :
      contains(["score_evaluation", "matching_reason", "company_extraction"], stage)
      && can(regex("^[A-Za-z0-9][A-Za-z0-9._-]{0,63}:[0-9]{1,5}(,[A-Za-z0-9][A-Za-z0-9._-]{0,63}:[0-9]{1,5})+$", replace(arms, " ", "")))
    ])
    error_message = "prompt_ab のキーは score_evaluation / matching_reason / company_extraction のいずれかで、値は「版:比率」を2つ以上カンマでつないだ形式にしてください。"
  }
}

variable "google_client_id" {
  type        = string
  description = "Google OAuthクライアントID。コールバックURL https://api.<domain_name>/api/auth/google/callback をGoogle Cloud Console側で許可しておくこと"
  default     = ""
}

variable "google_client_secret" {
  type      = string
  sensitive = true
  default   = ""
}

variable "github_client_id" {
  type        = string
  description = "GitHub OAuth AppのクライアントID。コールバックURL https://api.<domain_name>/api/auth/github/callback をGitHub側で許可しておくこと"
  default     = ""
}

variable "github_client_secret" {
  type      = string
  sensitive = true
  default   = ""
}

variable "resend_api_key" {
  type        = string
  description = "Resend(メール送信)のAPIキー(#756)"
  sensitive   = true
  default     = ""
}

variable "admin_secret" {
  type        = string
  description = "管理者認証シークレット。未指定なら本番専用の値を自動生成する(#1158)。stagingと同じ値を入れないこと"
  sensitive   = true
  default     = ""
}

variable "secret_values_managed_outside" {
  type        = bool
  description = "外部サービス由来のキー(OpenAI/Resend/OAuth)の値をSecrets Manager側で直接管理している場合はtrue。tfvarsに平文を置かずにplan/applyできるようにする(#1158)。このフラグが効くのは初期構築時のprecondition検査だけで、値の更新はfalseでもTerraformからは行えない(ignore_changesは常時有効で、tfvarsの値が入るのは初回作成時のみ)"
  default     = false
}

variable "additional_secret_arns" {
  type        = list(string)
  description = "Extra secret ARNs the backend execution role may read"
  default     = []
}

variable "frontend_api_base_url" {
  type        = string
  description = "NEXT_PUBLIC_API_BASE_URL。未指定なら https://api.<domain_name> を使用"
  default     = ""
}

variable "domain_name" {
  type        = string
  description = "購入済みドメイン（同名の Route53 ホストゾーンが既に存在すること）"
  default     = "shukatsu-ai.jp"
}

variable "enable_error_fallback" {
  type        = bool
  description = "frontendを常時CloudFront経由にし、ALBが500/502/503/504を返す場合(本番停止中を含む)にS3のOGP付き静的ページへフェイルオーバーするか"
  # 本番(shukatsu-ai.jp / *.shukatsu-ai.jp)は既にCloudFront経由で配信済みのため既定はtrue。
  # falseにするとcloudfront_app_proxyモジュールがcount=0になり、planが本番の
  # CloudFrontディストリビューション・ACM証明書・S3エラーページを破壊対象に含める。
  # 実際に「IAM権限不足の回避」でfalseへ倒したまま放置され、applyできない状態が続いた。
  default = true
}

# AI面接の音声認識モデル。既定はコード側と同じ gpt-transcribe。
# 実音声の誤り率は mini 23% / gpt-transcribe 18%。費用を優先するなら
# gpt-4o-mini-transcribe に戻せる（問題発話だけ gpt-transcribe へ再送される）。
variable "openai_whisper_model" {
  description = "AI面接のSTTモデル。費用を下げるなら gpt-4o-mini-transcribe に変更する"
  type        = string
  default     = "gpt-transcribe"
}

variable "gbizinfo_base_url" {
  type        = string
  description = "gBizINFO Web-APIのベースURL(#1360)。シークレットではないため環境変数として注入する"
  default     = "https://info.gbiz.go.jp/hojin"
}

variable "alarm_email" {
  type        = string
  description = "CloudWatchアラームの通知先メールアドレス。空ならアラームは状態を持つだけで誰にも届かない。購読はメール側でConfirmするまで有効にならない"
  default     = ""
}

variable "sentry_dsn" {
  type        = string
  description = "サーバー側(Backend/RAG)のSentry DSN。本番だけ未設定でエラーが記録されていなかった。空ならSentryは初期化されない"
  default     = ""
  sensitive   = true
}

variable "rag_sentry_dsn" {
  type        = string
  description = "RAG 専用の Sentry DSN（soc-rag）。空なら sentry_dsn（Backend と同じプロジェクト）へ送る"
  default     = ""
  sensitive   = true
}

variable "ai_model_premium" {
  type        = string
  description = "学生に見える判断（採点・面接応答・面接レポート・マッチング理由・ES添削・履歴書レビュー）の上位の層のモデル。空なら工程ごとの既定のまま（#1526）"
  default     = ""

  validation {
    condition     = var.ai_model_premium == "" || can(regex("^[A-Za-z0-9][A-Za-z0-9._:-]{0,99}$", var.ai_model_premium))
    error_message = "ai_model_premium はモデル名（英数字・.・_・:・-）か空文字にしてください。"
  }
}

variable "ai_model_light" {
  type        = string
  description = "内部の定型処理（企業情報の抽出・parse・要約）の軽量の層のモデル。空なら工程ごとの既定のまま（#1526）"
  default     = ""

  validation {
    condition     = var.ai_model_light == "" || can(regex("^[A-Za-z0-9][A-Za-z0-9._:-]{0,99}$", var.ai_model_light))
    error_message = "ai_model_light はモデル名（英数字・.・_・:・-）か空文字にしてください。"
  }
}

variable "es_improve_model" {
  type        = string
  description = "ES添削の改善文のモデル（OPENAI_ES_IMPROVE_MODEL、SOCAIAGENT-559）。空なら軽量の層（既定 gpt-4o-mini）。品質が落ちたら評価と同じモデルを入れて戻す"
  default     = ""

  validation {
    condition     = var.es_improve_model == "" || can(regex("^[A-Za-z0-9][A-Za-z0-9._:-]{0,99}$", var.es_improve_model))
    error_message = "es_improve_model はモデル名（英数字・.・_・:・-）か空文字にしてください。"
  }
}

variable "es_review_model" {
  type        = string
  description = "ES添削の評価のモデル（OPENAI_ES_REVIEW_MODEL、SOCAIAGENT-1083）。空なら上位の層（既定 gpt-4o）。AI_MODEL_PREMIUM と違い面接には効かない"
  default     = ""

  validation {
    condition     = var.es_review_model == "" || can(regex("^[A-Za-z0-9][A-Za-z0-9._:-]{0,99}$", var.es_review_model))
    error_message = "es_review_model はモデル名（英数字・.・_・:・-）か空文字にしてください。"
  }
}

# OpenAI 障害時の音声面接の縮退（#1833）。空なら縮退しない（今まで通り OpenAI だけ）。
# ローカルの推論先は #1832 で用意する。詳細は docs/wiki/ai-failover.md
variable "ai_failover_local_stt_url" {
  type        = string
  description = "Whisper.cpp の server の URL（例 http://10.0.0.5:8080）。空なら STT は縮退しない"
  default     = ""
}

variable "ai_failover_local_llm_url" {
  type        = string
  description = "OpenAI 互換の LLM（Ollama）の URL（例 http://10.0.0.5:11434/v1）。空なら LLM は縮退しない"
  default     = ""
}

variable "ai_failover_local_llm_model" {
  type        = string
  description = "ローカルの LLM のモデル。空ならアプリの既定（qwen3:1.7b）"
  default     = ""
}

variable "ai_failover_local_tts_url" {
  type        = string
  description = "VOICEVOX エンジンの URL（例 http://10.0.0.5:50021）。空なら TTS は縮退しない"
  default     = ""
}

variable "ai_failover_local_tts_speaker" {
  type        = string
  description = "VOICEVOX の話者 ID。空ならアプリの既定（1）"
  default     = ""
}

# Discord の受け口。既定では作らない。
# 今の受け口は staging の Lambda で、本番の起動/停止もそこが受ける。
# 有効にすると本番 ALB に同じ受け口ができる。朝のリマインドは別フラグで、
# staging と両方有効にすると同じ通知が2回投稿される（SOCAIAGENT-512）。
variable "discord_bot_enabled" {
  type        = bool
  description = "本番 ALB に Discord の受け口（Lambda）を作る。既定は false"
  default     = false
}

variable "discord_reminder_schedule_enabled" {
  type        = bool
  description = "本番の朝リマインドを発火する。既定は DISABLED。staging のスケジュールを止めてから true にする"
  default     = false
}

variable "discord_public_key" {
  type        = string
  description = "Discord Application の Public Key。未設定時は署名検証に失敗する"
  default     = ""
}

variable "discord_allowed_role_id" {
  type        = string
  description = "本番の起動/停止コマンドを実行できる Discord ロール ID"
  default     = ""
}

variable "github_dispatch_token" {
  type        = string
  sensitive   = true
  description = "Discord の /prod から本番起動ワークフローを即時起動する GitHub トークン。未設定でも次の毎時実行までは動く"
  default     = ""
}

variable "github_dispatch_repo" {
  type        = string
  description = "workflow_dispatch の対象リポジトリ(owner/repo)"
  default     = "ISCProduct/soc-ai-agent"
}

variable "backlog_api_key" {
  type        = string
  sensitive   = true
  description = "Discord から Backlog を読む・更新する API キー。Bot ユーザーのキーを入れる。個人のキーは入れない。未設定なら /link と /deadline は動かない"
  default     = ""
}

variable "discord_reminder_webhook_url" {
  type        = string
  sensitive   = true
  description = "朝のリマインドの投稿先 Discord Webhook URL。未設定ならリマインドは投稿しない"
  default     = ""
}

variable "backlog_reviewer_ids" {
  type        = string
  description = "PR確認待ちの課題でレビューを促す Backlog ユーザー ID（カンマ区切り）"
  default     = "2505302"
}

variable "github_repository" {
  description = "Terraform の CD を動かす GitHub リポジトリ(owner/name)。OIDC ロールの信頼条件に使う(SOCAIAGENT-979)"
  type        = string
  default     = "ISCProduct/soc-ai-agent"
}

variable "contact_notify_emails" {
  type        = string
  description = "お問い合わせフォーム（SOCAIAGENT-895）の受付を知らせる運営のメールアドレス（カンマ区切り）。開示請求・削除依頼もここに届く。既定は置かない（決めずに apply させない）"
}

variable "terms_version" {
  type        = string
  description = "運営承認済み利用規約の施行日（YYYY-MM-DD）。本文と揃えて設定する"
  default     = ""
}

variable "terms_body" {
  type        = string
  description = "運営承認済み利用規約のプレーンテキスト本文"
  default     = ""
}

variable "terms_reconsent_enabled" {
  type        = bool
  description = "既存利用者への事前告知後に再同意を有効にする"
  default     = false
}

variable "valkey_app_active" {
  description = "REDIS_URL に入れる Valkey ユーザー app のパスワード(a / b)。ローテーションで切り替える(docs/wiki/redis-jobs.md)"
  type        = string
  default     = "a"

  validation {
    condition     = contains(["a", "b"], var.valkey_app_active)
    error_message = "valkey_app_active は a か b。"
  }
}

# AWS WAF（SOCAIAGENT-1090）。count で導入し、ログ確認後に block へ切り替える
variable "waf_mode" {
  type        = string
  description = "WAF ルールの動作。count（記録のみ）または block（遮断）"
  default     = "count"

  validation {
    condition     = contains(["count", "block"], var.waf_mode)
    error_message = "waf_mode は \"count\" か \"block\" を指定してください。"
  }
}

variable "waf_rate_limit" {
  type        = number
  description = "WAF の IP 単位レート上限（5分あたりのリクエスト数）"
  default     = 2000
}

# 会話 Realtime（SOCAIAGENT-1097）。既定はオフで Turn のまま。オンにするのは承認後の apply。
# オフに戻すと Turn に戻る。初回の apply は既定の false をタスク定義に書く。
# その後の backend デプロイは、キーが既にあれば true / false を上書きしない。
# この変数を変えて apply すると、タスク定義の値が変わる。
# apply はタスク定義の新しいリビジョンを作るだけで、稼働中のタスクは切り替わらない。
# 有効化・停止は、その後の backend デプロイで新しいリビジョンのタスクに入れ替わり、旧タスクが止まった時点で完了する。
variable "interview_realtime_experiment" {
  type        = string
  description = "本番の会話 Realtime。true のときだけ Realtime。false なら Turn"
  default     = "false"

  validation {
    condition     = contains(["true", "false"], var.interview_realtime_experiment)
    error_message = "interview_realtime_experiment は \"true\" か \"false\" を指定してください。"
  }
}
