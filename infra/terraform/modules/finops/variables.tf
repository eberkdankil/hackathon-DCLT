variable "name" {
  type = string
}

variable "project_tag" {
  description = "Valor da tag Project usada para filtrar os custos."
  type        = string
}

variable "monthly_limit_usd" {
  type = number
}

variable "anomaly_threshold_usd" {
  type    = number
  default = 10
}

variable "alert_emails" {
  type = list(string)

  validation {
    condition     = length(var.alert_emails) > 0
    error_message = "Informe ao menos um e-mail para os alertas de custo."
  }
}

variable "tags" {
  type    = map(string)
  default = {}
}
