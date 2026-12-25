# 本番 ALB の入口に置く AWS WAF（SOCAIAGENT-1090）
# waf_mode = "count" で導入し、ログを確認してから "block" に切り替える。
# 戻すときは waf_mode = "count" にするだけでよい。
#
# 経路の判別: CloudFront は ALB へ X-Origin-Token（random_password.cloudfront_origin_token）を必ず付ける。
# これが一致するリクエストだけを「CloudFront 経由」と見なし、送信元は X-Forwarded-For から取る。
# 一致しないもの（api. や ALB の直叩き）は接続元 IP で数える。

locals {
  waf_managed_rule_groups = [
    "AWSManagedRulesAmazonIpReputationList",
    "AWSManagedRulesKnownBadInputsRuleSet",
    "AWSManagedRulesCommonRuleSet",
    "AWSManagedRulesSQLiRuleSet",
  ]

  # ログに残さないヘッダ（認証トークン・Cookie）
  waf_redacted_headers = [
    "authorization",
    "cookie",
    "x-user-token",
    "x-admin-token",
    "x-admin-email",
    "x-company-user-token",
    "x-origin-token",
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

          # 面接動画（最大500MB）などの大きな本文が ALB を通るため、本文サイズ制限は常に count
          dynamic "rule_action_override" {
            for_each = rule.value == "AWSManagedRulesCommonRuleSet" ? ["SizeRestrictions_BODY"] : []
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

  # CloudFront 経由: X-Forwarded-For の先頭の IP（CloudFront が付けた利用者の IP）で数える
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
        limit                 = var.waf_rate_limit
        aggregate_key_type    = "FORWARDED_IP"
        evaluation_window_sec = 300

        forwarded_ip_config {
          header_name       = "X-Forwarded-For"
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

  # ALB 直（api. と直叩き）: 接続元 IP で数える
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
