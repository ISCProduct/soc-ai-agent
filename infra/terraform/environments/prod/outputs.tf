output "vpc_id" {
  value = module.network.vpc_id
}

output "alb_dns_name" {
  value = module.alb.alb_dns_name
}

output "frontend_url" {
  value = "https://${var.domain_name}"
}

output "backend_url" {
  value = "https://api.${var.domain_name}"
}

output "rds_endpoint" {
  value = module.rds.address
}

output "s3_bucket" {
  value = module.s3.bucket_id
}

output "db_secret_arn" {
  value = module.secrets.db_secret_arn
}

output "ecs_cluster_name" {
  value = aws_ecs_cluster.this.name
}

output "backend_service_name" {
  value = module.backend.service_name
}

output "frontend_service_name" {
  value = module.frontend.service_name
}

output "rag_review_service_name" {
  value = module.rag_review.service_name
}

output "chroma_service_name" {
  value = module.chroma.service_name
}

output "redis_endpoint" {
  value = aws_elasticache_serverless_cache.valkey.endpoint[0].address
}

# GitHub の secrets(TF_PLAN_ROLE_ARN / TF_APPLY_ROLE_ARN)に登録する値(SOCAIAGENT-979)
output "gha_terraform_plan_role_arn" {
  value = aws_iam_role.tf_plan.arn
}

output "gha_terraform_apply_role_arn" {
  value = aws_iam_role.tf_apply.arn
}

# GitHub の secrets(PROD_UPTIME_ROLE_ARN / STAGING_UPTIME_ROLE_ARN)に登録する値(SOCAIAGENT-1086)
output "gha_prod_uptime_role_arn" {
  value = aws_iam_role.gha_prod_uptime.arn
}

output "gha_staging_uptime_role_arn" {
  value = aws_iam_role.gha_staging_uptime.arn
}

output "waf_web_acl_arn" {
  value = aws_wafv2_web_acl.prod.arn
}

output "alarm_topic_arn" {
  description = "アラームの SNS トピック。staging の alarm_relay.tf が Discord 中継 Lambda を購読させる（prod_alarm_topic_arn）"
  value       = aws_sns_topic.alarms.arn
}
