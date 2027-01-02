# ---------------------------------------------------------------- identidade / tags
variable "project" {
  type    = string
  default = "solidarytech"
}

variable "environment" {
  type    = string
  default = "dev"
}

variable "owner" {
  description = "Equipe responsável (tag Owner)."
  type        = string
  default     = "equipe-hackathon"
}

variable "cost_center" {
  type    = string
  default = "hackathon-fase5"
}

variable "region" {
  description = "O Learner Lab permite us-east-1 e us-west-2."
  type        = string
  default     = "us-east-1"
}

# ---------------------------------------------------------------- modo do ambiente
variable "lab_mode" {
  description = "AWS Academy Learner Lab: usa a LabRole em vez de criar roles IAM."
  type        = bool
  default     = true
}

variable "ephemeral" {
  description = "Ambiente descartável (sem deletion protection nem snapshot final)."
  type        = bool
  default     = true
}

variable "create_secrets" {
  description = "Publica credenciais no Secrets Manager (desligar se o lab bloquear)."
  type        = bool
  default     = true
}

# ---------------------------------------------------------------- rede
variable "vpc_cidr" {
  type    = string
  default = "10.20.0.0/16"
}

variable "az_count" {
  type    = number
  default = 2
}

variable "single_nat_gateway" {
  type    = bool
  default = true
}

# ---------------------------------------------------------------- EKS
variable "kubernetes_version" {
  type    = string
  default = null
}

variable "eks_public_access_cidrs" {
  description = "IPs autorizados na API do Kubernetes. O aws-up.sh preenche com o seu IP."
  type        = list(string)
  default     = ["192.0.2.1/32"] # TEST-NET (RFC 5737): placeholder que não dá acesso a ninguém
}

variable "eks_secrets_encryption" {
  type    = bool
  default = true
}

variable "node_instance_types" {
  type    = list(string)
  default = ["t3.medium"]
}

variable "node_capacity_type" {
  type    = string
  default = "ON_DEMAND"
}

variable "node_min" {
  type    = number
  default = 2
}

variable "node_desired" {
  description = "3 nós em dev: ArgoCD + plataforma + observabilidade (Prometheus, Loki, Tempo) + aplicação."
  type        = number
  default     = 3
}

variable "node_max" {
  type    = number
  default = 4
}

# ---------------------------------------------------------------- dados
variable "db_instance_class" {
  type    = string
  default = "db.t4g.micro"
}

variable "db_multi_az" {
  type    = bool
  default = false
}

variable "cache_engine" {
  type    = string
  default = "valkey"
}

variable "cache_node_type" {
  type    = string
  default = "cache.t4g.micro"
}

variable "cache_replicas" {
  type    = number
  default = 0
}

variable "dynamodb_table_name" {
  type    = string
  default = "SolidaryTechVolunteers"
}

# ---------------------------------------------------------------- FinOps
variable "enable_budgets" {
  description = "AWS Budgets + Cost Anomaly Detection (bloqueados no Learner Lab)."
  type        = bool
  default     = false
}

variable "monthly_budget_usd" {
  type    = number
  default = 50
}

variable "budget_alert_emails" {
  type    = list(string)
  default = []
}
