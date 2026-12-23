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

# Configuração para os manifests do Kubernetes (Fase 4). Sensível: contém senhas.
output "app_config" {
  sensitive = true
  value = {
    DONATION_DATABASE_URL = "postgres://${module.rds.username}:${module.rds.password}@${module.rds.address}:5432/donation_db?sslmode=require"
    NGO_DATABASE_URL      = "postgres://${module.rds.username}:${module.rds.password}@${module.rds.address}:5432/ngo_db?sslmode=require"
    REDIS_URL             = module.cache.url
    AWS_SQS_URL           = module.messaging.queue_url
    AWS_DYNAMODB_TABLE    = module.dynamodb.table_name
    AWS_REGION            = var.region
  }
}
