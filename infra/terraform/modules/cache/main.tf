# ElastiCache (Valkey por padrão) para idempotência, cache de ONGs e dedup de eventos.
#
# FinOps: Valkey é ~20% mais barato que Redis OSS no ElastiCache e compatível com os clientes
# (go-redis, redis-py). TLS em trânsito + AUTH token: os clientes usam rediss://:token@host:6379.

resource "random_password" "auth" {
  length  = 48
  special = false
}

resource "aws_elasticache_subnet_group" "this" {
  name       = var.name
  subnet_ids = var.subnet_ids
  tags       = var.tags
}

resource "aws_security_group" "this" {
  name        = "${var.name}-cache"
  description = "Valkey/Redis: acesso apenas a partir dos nos do EKS"
  vpc_id      = var.vpc_id
  tags        = merge(var.tags, { Name = "${var.name}-cache" })
}

resource "aws_vpc_security_group_ingress_rule" "from_allowed" {
  for_each = var.allowed_security_groups # chaves fixas; os IDs só existem após o apply

  security_group_id            = aws_security_group.this.id
  referenced_security_group_id = each.value
  ip_protocol                  = "tcp"
  from_port                    = 6379
  to_port                      = 6379
  description                  = "Valkey a partir do cluster"
}

resource "aws_elasticache_replication_group" "this" {
  replication_group_id = var.name
  description          = "SolidaryTech: cache e idempotencia"

  engine             = var.engine
  node_type          = var.node_type
  num_cache_clusters = var.replicas + 1
  port               = 6379

  automatic_failover_enabled = var.replicas > 0
  multi_az_enabled           = var.replicas > 0

  subnet_group_name  = aws_elasticache_subnet_group.this.name
  security_group_ids = [aws_security_group.this.id]

  at_rest_encryption_enabled = true
  transit_encryption_enabled = true
  auth_token                 = random_password.auth.result

  snapshot_retention_limit = var.snapshot_retention_days
  apply_immediately        = true

  tags = var.tags
}
