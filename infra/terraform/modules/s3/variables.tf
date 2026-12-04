variable "project_name" {
  type = string
}

variable "force_destroy" {
  type        = bool
  description = "Allow terraform destroy to delete non-empty bucket (staging OK)"
  default     = true
}

variable "tags" {
  type    = map(string)
  default = {}
}

variable "cors_allowed_origins" {
  type        = list(string)
  description = "面接録画をブラウザから直接 PUT してよいオリジン（SOCAIAGENT-830）。空なら CORS を設定しない"
  default     = []
}
