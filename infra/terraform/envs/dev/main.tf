# Ambiente dev da SolidaryTech: efêmero, criado e destruído a cada sessão do Learner Lab.
# Ver scripts/aws-up.sh e scripts/aws-down.sh.

data "aws_caller_identity" "current" {}
data "aws_partition" "current" {}

locals {
  name = "${var.project}-${var.environment}"

  # No Learner Lab não é possível criar roles: cluster e nós usam a LabRole.
  lab_role_arn     = "arn:${data.aws_partition.current.partition}:iam::${data.aws_caller_identity.current.account_id}:role/LabRole"
  cluster_role_arn = var.lab_mode ? local.lab_role_arn : module.iam[0].cluster_role_arn
  node_role_arn    = var.lab_mode ? local.lab_role_arn : module.iam[0].node_role_arn
}

module "iam" {
  source = "../../modules/iam"
  count  = var.lab_mode ? 0 : 1

  name = local.name
  tags = { Service = "platform" }
}

module "network" {
  source = "../../modules/network"

  name               = local.name
  cidr               = var.vpc_cidr
  az_count           = var.az_count
  single_nat_gateway = var.single_nat_gateway
  tags               = { Service = "platform" }
}

module "eks" {
  source = "../../modules/eks"

  name                      = local.name
  kubernetes_version        = var.kubernetes_version
  cluster_role_arn          = local.cluster_role_arn
  node_role_arn             = local.node_role_arn
  subnet_ids                = module.network.private_subnet_ids
  public_access_cidrs       = var.eks_public_access_cidrs
  enable_secrets_encryption = var.eks_secrets_encryption
  node_instance_types       = var.node_instance_types
  node_capacity_type        = var.node_capacity_type
  node_min                  = var.node_min
  node_desired              = var.node_desired
  node_max                  = var.node_max
  tags                      = { Service = "platform" }
}

module "rds" {
  source = "../../modules/rds"

  name                    = local.name
  vpc_id                  = module.network.vpc_id
  subnet_ids              = module.network.data_subnet_ids
  allowed_security_groups = { eks = module.eks.cluster_security_group_id }
  instance_class          = var.db_instance_class
  multi_az                = var.db_multi_az
  ephemeral               = var.ephemeral
  create_secret           = var.create_secrets
  tags                    = { Service = "data" }
}

module "cache" {
  source = "../../modules/cache"

  name                    = local.name
  vpc_id                  = module.network.vpc_id
  subnet_ids              = module.network.data_subnet_ids
  allowed_security_groups = { eks = module.eks.cluster_security_group_id }
  engine                  = var.cache_engine
  node_type               = var.cache_node_type
  replicas                = var.cache_replicas
  tags                    = { Service = "data" }
}

module "messaging" {
  source = "../../modules/messaging"

  name = "${local.name}-donations"
  tags = { Service = "donation" }
}

module "dynamodb" {
  source = "../../modules/dynamodb"

  name                   = var.dynamodb_table_name
  point_in_time_recovery = true
  deletion_protection    = !var.ephemeral
  tags                   = { Service = "volunteer" }
}

module "finops" {
  source = "../../modules/finops"
  count  = var.enable_budgets ? 1 : 0

  name              = local.name
  project_tag       = var.project
  monthly_limit_usd = var.monthly_budget_usd
  alert_emails      = var.budget_alert_emails
  tags              = { Service = "platform" }
}
