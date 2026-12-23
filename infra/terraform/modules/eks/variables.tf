variable "name" {
  type = string
}

variable "kubernetes_version" {
  description = "Versão do Kubernetes. null = padrão mais recente do EKS."
  type        = string
  default     = null
}

variable "cluster_role_arn" {
  type = string
}

variable "node_role_arn" {
  type = string
}

variable "subnet_ids" {
  description = "Subnets privadas para o plano de dados e os nós."
  type        = list(string)
}

variable "endpoint_public_access" {
  description = "Expõe a API do Kubernetes na internet (restrita a public_access_cidrs). false em prod."
  type        = bool
  default     = true
}

variable "public_access_cidrs" {
  description = "CIDRs autorizados a acessar a API do Kubernetes pela internet."
  type        = list(string)

  validation {
    condition     = !contains(var.public_access_cidrs, "0.0.0.0/0")
    error_message = "Não exponha a API do Kubernetes para 0.0.0.0/0; informe o seu IP (/32)."
  }
}

variable "enable_secrets_encryption" {
  description = "Criptografa Secrets do Kubernetes com uma chave KMS própria."
  type        = bool
  default     = true
}

variable "log_retention_days" {
  type    = number
  default = 7
}

variable "node_instance_types" {
  description = "Vários tipos aumentam a chance de capacidade Spot."
  type        = list(string)
  default     = ["t3.medium"]
}

variable "node_capacity_type" {
  description = "ON_DEMAND ou SPOT."
  type        = string
  default     = "ON_DEMAND"

  validation {
    condition     = contains(["ON_DEMAND", "SPOT"], var.node_capacity_type)
    error_message = "node_capacity_type deve ser ON_DEMAND ou SPOT."
  }
}

variable "node_min" {
  type    = number
  default = 2
}

variable "node_desired" {
  type    = number
  default = 2
}

variable "node_max" {
  type    = number
  default = 4
}

variable "node_disk_size" {
  type    = number
  default = 20
}

variable "tags" {
  type    = map(string)
  default = {}
}
