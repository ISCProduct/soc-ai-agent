output "service_name" {
  value = aws_ecs_service.this.name
}

output "task_definition_arn" {
  value = aws_ecs_task_definition.this.arn
}

# 呼び出し側でサービス固有の権限（backend の Polly など）を足すために使う
output "task_role_name" {
  value = aws_iam_role.task.name
}

# 呼び出し側でログのメトリクスフィルタ（prod/log_alarms.tf）を置くために使う
output "log_group_name" {
  value = aws_cloudwatch_log_group.this.name
}
