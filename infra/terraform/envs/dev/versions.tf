terraform {
  required_version = ">= 1.11" # lock nativo do S3 (use_lockfile)

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.75"
    }
    random = {
      source  = "hashicorp/random"
      version = "~> 3.9"
    }
  }

  # O bucket é por conta AWS (solidarytech-tfstate-<account_id>) e é informado pelo
  # scripts/aws-up.sh: terraform init -backend-config="bucket=..."
  backend "s3" {
    key          = "dev/terraform.tfstate"
    region       = "us-east-1"
    encrypt      = true
    use_lockfile = true # lock nativo do S3, sem tabela DynamoDB
  }
}
