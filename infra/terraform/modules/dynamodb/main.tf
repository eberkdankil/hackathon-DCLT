# Tabela de voluntários (volunteer-service).
#
# On-demand (paga por requisição: custo zero sem uso) e GSI ngo_id-index para a listagem
# por ONG via Query, em vez de Scan na tabela inteira.

resource "aws_dynamodb_table" "volunteers" {
  name         = var.name
  billing_mode = "PAY_PER_REQUEST"
  hash_key     = "volunteer_id"

  attribute {
    name = "volunteer_id"
    type = "S"
  }

  attribute {
    name = "ngo_id"
    type = "N"
  }

  global_secondary_index {
    name            = "ngo_id-index"
    projection_type = "ALL"

    key_schema {
      attribute_name = "ngo_id"
      key_type       = "HASH"
    }
  }

  point_in_time_recovery {
    enabled = var.point_in_time_recovery # restauração em qualquer segundo dos últimos 35 dias
  }

  server_side_encryption {
    enabled = true
  }

  deletion_protection_enabled = var.deletion_protection

  tags = var.tags
}
