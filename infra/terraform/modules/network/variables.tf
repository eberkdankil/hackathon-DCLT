variable "name" {
  description = "Prefixo dos nomes dos recursos."
  type        = string
}

variable "cidr" {
  description = "Bloco CIDR da VPC."
  type        = string
  default     = "10.20.0.0/16"
}

variable "az_count" {
  description = "Quantidade de zonas de disponibilidade (EKS exige pelo menos 2)."
  type        = number
  default     = 2

  validation {
    condition     = var.az_count >= 2 && var.az_count <= 3
    error_message = "az_count deve ser 2 ou 3."
  }
}

variable "single_nat_gateway" {
  description = "true = 1 NAT para todas as AZs (barato, dev). false = 1 NAT por AZ (resiliente, prod)."
  type        = bool
  default     = true
}

variable "tags" {
  description = "Tags adicionais (as tags padrão vêm do provider)."
  type        = map(string)
  default     = {}
}
