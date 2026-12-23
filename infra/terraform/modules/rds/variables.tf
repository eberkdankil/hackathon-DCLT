variable "name" {
  type = string
}

variable "vpc_id" {
  type = string
}

variable "subnet_ids" {
  description = "Subnets da camada de dados (sem rota para a internet)."
  type        = list(string)
}

variable "allowed_security_groups" {
  description = "Security groups autorizados na porta 5432, por nome fixo (ex.: { eks = sg-... })."
  type        = map(string)
}

variable "engine_version" {
  description = "Versão major do PostgreSQL (o RDS escolhe o minor padrão)."
  type        = string
  default     = "17"
}

variable "instance_class" {
  type    = string
  default = "db.t4g.micro"
}

variable "allocated_storage" {
  type    = number
  default = 20
}

variable "max_allocated_storage" {
  type    = number
  default = 50
}

variable "username" {
  type    = string
  default = "solidary"
}

variable "multi_az" {
  description = "Standby síncrono em outra AZ (prod). Dobra o custo."
  type        = bool
  default     = false
}

variable "backup_retention_days" {
  type    = number
  default = 1
}

variable "ephemeral" {
  description = "Ambiente descartável: sem proteção contra exclusão, sem snapshot final, segredo apagado na hora."
  type        = bool
  default     = true
}

variable "create_secret" {
  description = "Publica credenciais e URLs no Secrets Manager."
  type        = bool
  default     = true
}

variable "tags" {
  type    = map(string)
  default = {}
}
