provider "aws" {
  region = var.region

  # FinOps: todo recurso nasce com estas tags (ativar Project/Environment/Service/CostCenter
  # como Cost Allocation Tags no Billing para ratear custos).
  default_tags {
    tags = {
      Project     = var.project
      Environment = var.environment
      Owner       = var.owner
      CostCenter  = var.cost_center
      ManagedBy   = "terraform"
      Repository  = "hackathon-DCLT"
    }
  }
}
