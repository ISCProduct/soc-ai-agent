# 本番 ALB の入口に置く AWS WAF（SOCAIAGENT-1090）
# Count で導入してログを確認し、waf_mode = "block" に切り替えた（SOCAIAGENT-1106）。
# 戻すときは waf_mode = "count" にするだけでよい。
#
# 経路の判別: CloudFront は ALB へ X-Origin-Token（random_password.cloudfront_origin_token）を必ず付ける。
# これが一致するリクエストだけを「CloudFront 経由」と見なし、送信元は CloudFront Function が付ける X-Viewer-IP から取る。
# 一致しないもの（api. や ALB の直叩き）は接続元 IP で数える。

locals {
  waf_managed_rule_groups = [
    "AWSManagedRulesAmazonIpReputationList",
    "AWSManagedRulesKnownBadInputsRuleSet",
    "AWSManagedRulesCommonRuleSet",
    "AWSManagedRulesSQLiRuleSet",
  ]

  # block でも Count のままにするルール（正規の利用に当たる、または当たりうる）
  waf_count_rules = {
    AWSManagedRulesCommonRuleSet = [
      "SizeRestrictions_BODY", # 面接動画（最大500MB）などのファイル送信と、CI の更新情報の取り込みが上限を超える
      "NoUserAgent_HEADER",    # frontend(BFF) から api. への呼び出しは User-Agent を付けない
      # 以下は本文の中身を見るルール。ES・職務経歴書・チャット・PR 本文などの自由記述に当たりうる
      "CrossSiteScripting_BODY",
      "GenericLFI_BODY",
      "GenericRFI_BODY",
      "EC2MetaDataSSRF_BODY",
    ]
    AWSManagedRulesSQLiRuleSet = ["SQLi_BODY"]
  }

  # 接続元 IP で数えない通信の目印（ヘッダー名 = 値）
  waf_trusted_headers = {
    "x-origin-token"   = random_password.cloudfront_origin_token.result
    "x-internal-token" = random_password.bff_internal_token.result
  }

  # ログに残さないヘッダ（認証トークン・Cookie）
  waf_redacted_headers = [
    "authorization",
    "cookie",
    "x-user-token",
    "x-admin-token",
    "x-admin-email",
    "x-company-user-token",
    "x-origin-token",
    "x-internal-token",
  ]
}

resource "aws_wafv2_web_acl" "prod" {
  name  = "soc-ai-agent-prod"
  scope = "REGIONAL"

  default_action {
    allow {}
  }

  dynamic "rule" {
    for_each = local.waf_managed_rule_groups
    content {
      name     = rule.value
      priority = rule.key

      override_action {
        dynamic "count" {
          for_each = var.waf_mode == "count" ? [1] : []
          content {}
        }
        dynamic "none" {
          for_each = var.waf_mode == "block" ? [1] : []
          content {}
        }
      }

      statement {
        managed_rule_group_statement {
          name        = rule.value
          vendor_name = "AWS"

          # IP 評価は接続元 IP しか見ない。CloudFront 経由はエッジの IP になるので ALB 直だけに限る
          dynamic "scope_down_statement" {
            for_each = rule.value == "AWSManagedRulesAmazonIpReputationList" ? [1] : []
            content {
              not_statement {
                statement {
                  byte_match_statement {
                    search_string         = random_password.cloudfront_origin_token.result
                    positional_constraint = "EXACTLY"
                    field_to_match {
                      single_header {
                        name = "x-origin-token"
                      }
                    }
                    text_transformation {
                      priority = 0
                      type     = "NONE"
                    }
                  }
                }
              }
            }
          }

          dynamic "rule_action_override" {
            for_each = lookup(local.waf_count_rules, rule.value, [])
            content {
              name = rule_action_override.value
              action_to_use {
                count {}
              }
            }
          }
        }
      }

      visibility_config {
        cloudwatch_metrics_enabled = true
        metric_name                = rule.value
        sampled_requests_enabled   = true
      }
    }
  }

  # CloudFront 経由: CloudFront Function が付ける X-Viewer-IP（接続元 IP）で数える
  rule {
    name     = "rate-per-ip-cloudfront"
    priority = length(local.waf_managed_rule_groups)

    action {
      dynamic "count" {
        for_each = var.waf_mode == "count" ? [1] : []
        content {}
      }
      dynamic "block" {
        for_each = var.waf_mode == "block" ? [1] : []
        content {}
      }
    }

    statement {
      rate_based_statement {
        limit                 = var.waf_rate_limit_cloudfront
        aggregate_key_type    = "FORWARDED_IP"
        evaluation_window_sec = 300

        forwarded_ip_config {
          header_name       = "X-Viewer-IP"
          fallback_behavior = "MATCH"
        }

        scope_down_statement {
          byte_match_statement {
            search_string         = random_password.cloudfront_origin_token.result
            positional_constraint = "EXACTLY"
            field_to_match {
              single_header {
                name = "x-origin-token"
              }
            }
            text_transformation {
              priority = 0
              type     = "NONE"
            }
          }
        }
      }
    }

    visibility_config {
      cloudwatch_metrics_enabled = true
      metric_name                = "rate-per-ip-cloudfront"
      sampled_requests_enabled   = true
    }
  }

  # ALB 直（api. と直叩き）: 接続元 IP で数える。
  # BFF(frontend) も api. を通るが、全利用者が BFF の出口 IP 1つに見えるので、内部トークンが一致する通信は除く。
  # その元になった利用者のアクセスは、上の rate-per-ip-cloudfront で数えている。
  rule {
    name     = "rate-per-ip-direct"
    priority = length(local.waf_managed_rule_groups) + 1

    action {
      dynamic "count" {
        for_each = var.waf_mode == "count" ? [1] : []
        content {}
      }
      dynamic "block" {
        for_each = var.waf_mode == "block" ? [1] : []
        content {}
      }
    }

    statement {
      rate_based_statement {
        limit                 = var.waf_rate_limit
        aggregate_key_type    = "IP"
        evaluation_window_sec = 300

        scope_down_statement {
          not_statement {
            statement {
              or_statement {
                dynamic "statement" {
                  for_each = local.waf_trusted_headers
                  content {
                    byte_match_statement {
                      search_string         = statement.value
                      positional_constraint = "EXACTLY"
                      field_to_match {
                        single_header {
                          name = statement.key
                        }
                      }
                      text_transformation {
                        priority = 0
                        type     = "NONE"
                      }
                    }
                  }
                }
              }
            }
          }
        }
      }
    }

    visibility_config {
      cloudwatch_metrics_enabled = true
      metric_name                = "rate-per-ip-direct"
      sampled_requests_enabled   = true
    }
  }

  visibility_config {
    cloudwatch_metrics_enabled = true
    metric_name                = "soc-ai-agent-prod"
    sampled_requests_enabled   = true
  }

  tags = local.tags

  # X-Viewer-IP を付け始めてから、レート制限の参照先を切り替える
  depends_on = [module.cloudfront_app_proxy]
}

resource "aws_wafv2_web_acl_association" "alb" {
  resource_arn = module.alb.alb_arn
  web_acl_arn  = aws_wafv2_web_acl.prod.arn
}

# WAF のログ送信先は名前が aws-waf-logs- で始まる必要がある
resource "aws_cloudwatch_log_group" "waf" {
  name              = "aws-waf-logs-soc-ai-agent-prod"
  retention_in_days = 14
  tags              = local.tags
}

resource "aws_wafv2_web_acl_logging_configuration" "prod" {
  resource_arn            = aws_wafv2_web_acl.prod.arn
  log_destination_configs = [aws_cloudwatch_log_group.waf.arn]

  dynamic "redacted_fields" {
    for_each = local.waf_redacted_headers
    content {
      single_header {
        name = redacted_fields.value
      }
    }
  }

  redacted_fields {
    query_string {}
  }

  # ALLOW は捨て、BLOCK と COUNT（rule_action_override の count = EXCLUDED_AS_COUNT を含む）だけ残す
  logging_filter {
    default_behavior = "DROP"

    filter {
      behavior    = "KEEP"
      requirement = "MEETS_ANY"

      condition {
        action_condition {
          action = "BLOCK"
        }
      }
      condition {
        action_condition {
          action = "COUNT"
        }
      }
      condition {
        action_condition {
          action = "EXCLUDED_AS_COUNT"
        }
      }
    }
  }
}
