# Controle de custos: orçamento com alertas e detecção de anomalias.
#
# Filtra pela tag Project (ativada como Cost Allocation Tag no Billing), então mede só
# o que é da SolidaryTech. No Learner Lab o Billing é bloqueado: o env usa enable = false
# e o controle fica no painel de créditos do lab + Infracost no PR.

resource "aws_budgets_budget" "monthly" {
  name         = "${var.name}-mensal"
  budget_type  = "COST"
  limit_amount = tostring(var.monthly_limit_usd)
  limit_unit   = "USD"
  time_unit    = "MONTHLY"

  cost_filter {
    name   = "TagKeyValue"
    values = [format("user:Project$%s", var.project_tag)] # formato da API: user:<chave>$<valor>
  }

  # Alertas sobre o gasto real...
  dynamic "notification" {
    for_each = [50, 80, 100]
    content {
      comparison_operator        = "GREATER_THAN"
      threshold                  = notification.value
      threshold_type             = "PERCENTAGE"
      notification_type          = "ACTUAL"
      subscriber_email_addresses = var.alert_emails
    }
  }

  # ...e sobre a previsão: avisa antes de estourar.
  notification {
    comparison_operator        = "GREATER_THAN"
    threshold                  = 100
    threshold_type             = "PERCENTAGE"
    notification_type          = "FORECASTED"
    subscriber_email_addresses = var.alert_emails
  }

  tags = var.tags
}

resource "aws_ce_anomaly_monitor" "services" {
  name              = "${var.name}-servicos"
  monitor_type      = "DIMENSIONAL"
  monitor_dimension = "SERVICE"
  tags              = var.tags
}

resource "aws_ce_anomaly_subscription" "daily" {
  name             = "${var.name}-anomalias"
  frequency        = "DAILY"
  monitor_arn_list = [aws_ce_anomaly_monitor.services.arn]

  # avisa quando o impacto de uma anomalia passa de X dólares
  threshold_expression {
    dimension {
      key           = "ANOMALY_TOTAL_IMPACT_ABSOLUTE"
      match_options = ["GREATER_THAN_OR_EQUAL"]
      values        = [tostring(var.anomaly_threshold_usd)]
    }
  }

  dynamic "subscriber" {
    for_each = var.alert_emails
    content {
      type    = "EMAIL"
      address = subscriber.value
    }
  }

  tags = var.tags
}
