variable "name" {
  description = "Nome da fila principal (a DLQ recebe o sufixo -dlq)."
  type        = string
}

variable "max_receive_count" {
  type    = number
  default = 5
}

variable "tags" {
  type    = map(string)
  default = {}
}
