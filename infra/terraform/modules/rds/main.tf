# PostgreSQL gerenciado (RDS) para ngo_db e donation_db.
#
# Uma instância com dois databases (ADR-003: custo). O database inicial é donation_db; o ngo_db
# é criado pelo Job de migração na Fase 4. TLS obrigatório (rds.force_ssl) e criptografia em repouso.

resource "random_password" "master" {
  length  = 32
  special = false # evita escapar caracteres na DATABASE_URL
}

resource "aws_db_subnet_group" "this" {
  name       = var.name
  subnet_ids = var.subnet_ids
  tags       = var.tags
}

resource "aws_security_group" "this" {
  name        = "${var.name}-postgres"
  description = "PostgreSQL: acesso apenas a partir dos nos do EKS"
  vpc_id      = var.vpc_id
  tags        = merge(var.tags, { Name = "${var.name}-postgres" })
}

resource "aws_vpc_security_group_ingress_rule" "from_allowed" {
  for_each = var.allowed_security_groups # chaves fixas; os IDs só existem após o apply

  security_group_id            = aws_security_group.this.id
  referenced_security_group_id = each.value
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
  description                  = "PostgreSQL a partir do cluster"
}

resource "aws_db_parameter_group" "this" {
  name_prefix = "${var.name}-pg17-"
  family      = "postgres17"
  description = "SolidaryTech: TLS obrigatorio e log de consultas lentas"

  parameter {
    name         = "rds.force_ssl"
    value        = "1"
    apply_method = "pending-reboot" # parâmetro estático: vale desde a criação da instância
  }

  parameter {
    name  = "log_min_duration_statement"
    value = "500" # ms: consultas lentas vão para o log
  }

  tags = var.tags

  lifecycle {
    create_before_destroy = true
  }
}

resource "aws_db_instance" "this" {
  identifier     = var.name
  engine         = "postgres"
  engine_version = var.engine_version
  instance_class = var.instance_class

  allocated_storage     = var.allocated_storage
  max_allocated_storage = var.max_allocated_storage # autoscaling de disco
  storage_type          = "gp3"
  storage_encrypted     = true

  db_name  = "donation_db"
  username = var.username
  password = random_password.master.result
  port     = 5432

  db_subnet_group_name   = aws_db_subnet_group.this.name
  vpc_security_group_ids = [aws_security_group.this.id]
  parameter_group_name   = aws_db_parameter_group.this.name
  publicly_accessible    = false
  multi_az               = var.multi_az

  iam_database_authentication_enabled = true
  auto_minor_version_upgrade          = true
  copy_tags_to_snapshot               = true

  backup_retention_period  = var.backup_retention_days
  backup_window            = "06:00-06:30" # 03:00 BRT
  maintenance_window       = "sun:06:30-sun:07:30"
  delete_automated_backups = var.ephemeral

  deletion_protection       = !var.ephemeral
  skip_final_snapshot       = var.ephemeral
  final_snapshot_identifier = var.ephemeral ? null : "${var.name}-final"
  apply_immediately         = var.ephemeral

  tags = var.tags

  lifecycle {
    # Minors são atualizados pela AWS (auto_minor_version_upgrade): o valor real vira "17.x"
    # e não deve gerar diff. Upgrade de major é deliberado: remover isto e mudar engine_version.
    ignore_changes = [engine_version]
  }
}

# Credenciais e URLs de conexão no Secrets Manager (lidas pelo External Secrets na Fase 4).
resource "aws_secretsmanager_secret" "this" {
  count = var.create_secret ? 1 : 0

  name        = "${var.name}/postgres"
  description = "Credenciais e DATABASE_URLs do PostgreSQL da SolidaryTech"
  # 0 = apaga na hora: o ambiente é recriado a cada sessão com o mesmo nome
  recovery_window_in_days = var.ephemeral ? 0 : 7
  tags                    = var.tags
}

resource "aws_secretsmanager_secret_version" "this" {
  count = var.create_secret ? 1 : 0

  secret_id = aws_secretsmanager_secret.this[0].id
  secret_string = jsonencode({
    host         = aws_db_instance.this.address
    port         = aws_db_instance.this.port
    username     = var.username
    password     = random_password.master.result
    ngo_url      = "postgres://${var.username}:${random_password.master.result}@${aws_db_instance.this.address}:5432/ngo_db?sslmode=require"
    donation_url = "postgres://${var.username}:${random_password.master.result}@${aws_db_instance.this.address}:5432/donation_db?sslmode=require"
  })
}
