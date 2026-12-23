variable "name" {
  type = string
}

variable "vpc_id" {
  type = string
}

variable "subnet_ids" {
  type = list(string)
}

variable "allowed_security_groups" {
  description = "Security groups autorizados na porta 6379, por nome fixo (ex.: { eks = sg-... })."
  type        = map(string)
}

variable "engine" {
  description = "valkey (mais barato) ou redis."
  type        = string
  default     = "valkey"

  validation {
    condition     = contains(["valkey", "redis"], var.engine)
    error_message = "engine deve ser valkey ou redis."
  }
}

variable "node_type" {
  type    = string
  default = "cache.t4g.micro"
}

variable "replicas" {
  description = "Réplicas além do primário. >0 habilita failover automático multi-AZ (prod)."
  type        = number
  default     = 0
}

variable "snapshot_retention_days" {
  description = "0 em dev: o cache é reconstruível e o ambiente é efêmero."
  type        = number
  default     = 0
}

variable "tags" {
  type    = map(string)
  default = {}
}
