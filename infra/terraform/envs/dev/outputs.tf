output "region" {
  value = var.region
}

output "cluster_name" {
  value = module.eks.cluster_name
}

output "cluster_version" {
  value = module.eks.cluster_version
}

output "kubeconfig_command" {
  value = "aws eks update-kubeconfig --region ${var.region} --name ${module.eks.cluster_name}"
}

output "postgres_address" {
  value = module.rds.address
}

output "postgres_secret_arn" {
  value = module.rds.secret_arn
}

output "cache_endpoint" {
  value = module.cache.endpoint
}

output "sqs_queue_url" {
  value = module.messaging.queue_url
}

output "sqs_dlq_url" {
  value = module.messaging.dlq_url
}

output "dynamodb_table" {
  value = module.dynamodb.table_name
}

output "nat_public_ips" {
  value = module.network.nat_public_ips
}

output "app_config_secret_name" {
  description = "Segredo lido pelo External Secrets Operator (ClusterSecretStore aws-secrets-manager)."
  value       = var.create_secrets ? aws_secretsmanager_secret.app[0].name : null
}

# Mesma configuração do segredo, para depuração local. Sensível: contém senhas.
output "app_config" {
  sensitive = true
  value     = local.app_config
}
