# Cluster EKS + managed node group.
#
# As roles IAM chegam prontas por variável: no AWS Academy Learner Lab não é permitido criar
# roles, então usamos a LabRole para o cluster e para os nós. Em uma conta real, o módulo
# ../iam cria roles dedicadas e os pods usariam Pod Identity (sem credenciais no nó).

# Log group criado antes do cluster para controlar a retenção (o padrão da AWS é "nunca expira").
resource "aws_cloudwatch_log_group" "cluster" {
  name              = "/aws/eks/${var.name}/cluster"
  retention_in_days = var.log_retention_days
  tags              = var.tags
}

# Chave KMS para criptografar Secrets do Kubernetes (envelope encryption no etcd).
resource "aws_kms_key" "secrets" {
  count = var.enable_secrets_encryption ? 1 : 0

  description             = "${var.name}: criptografia de Secrets do Kubernetes"
  enable_key_rotation     = true
  deletion_window_in_days = 7
  tags                    = var.tags
}

# Risco aceito (dev / Learner Lab) — AWS-0040 e AWS-0041:
# a API do Kubernetes tem endpoint público, mas restrito ao IP /32 de quem opera (validação
# em var.public_access_cidrs proíbe 0.0.0.0/0). Endpoint só privado exigiria bastion/VPN na
# VPC para kubectl e bootstrap do ArgoCD. Em prod: endpoint_public_access = false.
#trivy:ignore:AWS-0040
#trivy:ignore:AWS-0041
resource "aws_eks_cluster" "this" {
  name     = var.name
  version  = var.kubernetes_version # null = versão padrão mais recente do EKS
  role_arn = var.cluster_role_arn

  enabled_cluster_log_types = ["audit", "authenticator"]

  vpc_config {
    subnet_ids              = var.subnet_ids
    endpoint_private_access = true
    endpoint_public_access  = var.endpoint_public_access
    # A API do Kubernetes só aceita conexões destes IPs (o script aws-up.sh passa o IP de quem sobe).
    # O deploy é GitOps (ArgoCD de dentro do cluster), então o CI não precisa de acesso à API.
    public_access_cidrs = var.public_access_cidrs
  }

  access_config {
    authentication_mode                         = "API"
    bootstrap_cluster_creator_admin_permissions = true # quem roda o terraform vira admin
  }

  dynamic "encryption_config" {
    for_each = var.enable_secrets_encryption ? [1] : []
    content {
      resources = ["secrets"]
      provider {
        key_arn = aws_kms_key.secrets[0].arn
      }
    }
  }

  tags = var.tags

  depends_on = [aws_cloudwatch_log_group.cluster]
}

# ---------------------------------------------------------------- nós

# Launch template: IMDSv2 obrigatório e disco criptografado.
# hop limit 2: sem Pod Identity/IRSA (Learner Lab), os pods usam a role do nó via IMDS,
# e o salto extra do container exige limite 2.
resource "aws_launch_template" "nodes" {
  name_prefix = "${var.name}-nodes-"

  metadata_options {
    http_endpoint               = "enabled"
    http_tokens                 = "required"
    http_put_response_hop_limit = 2
  }

  block_device_mappings {
    device_name = "/dev/xvda"
    ebs {
      volume_size           = var.node_disk_size
      volume_type           = "gp3"
      encrypted             = true
      delete_on_termination = true
    }
  }

  tag_specifications {
    resource_type = "instance"
    tags          = merge(var.tags, { Name = "${var.name}-node" })
  }

  tag_specifications {
    resource_type = "volume"
    tags          = merge(var.tags, { Name = "${var.name}-node" })
  }

  tags = var.tags
}

resource "aws_eks_node_group" "apps" {
  cluster_name    = aws_eks_cluster.this.name
  node_group_name = "apps"
  node_role_arn   = var.node_role_arn
  subnet_ids      = var.subnet_ids

  ami_type       = "AL2023_x86_64_STANDARD"
  capacity_type  = var.node_capacity_type
  instance_types = var.node_instance_types

  scaling_config {
    min_size     = var.node_min
    desired_size = var.node_desired
    max_size     = var.node_max
  }

  update_config {
    max_unavailable = 1
  }

  launch_template {
    id      = aws_launch_template.nodes.id
    version = aws_launch_template.nodes.latest_version
  }

  labels = {
    "solidarytech/pool" = "apps"
  }

  tags = var.tags

  lifecycle {
    # o cluster autoscaler / Karpenter ajusta desired_size em runtime
    ignore_changes = [scaling_config[0].desired_size]
  }

  # nós nascem com o CNI já em prefix delegation (max-pods correto)
  depends_on = [aws_eks_addon.vpc_cni]
}

# ---------------------------------------------------------------- add-ons gerenciados

# VPC CNI criado ANTES dos nós, já configurado:
#   - prefix delegation: cada ENI recebe blocos /28 → até 110 pods por nó (sem isso, um
#     t3.medium comporta só 17 pods e o cluster lota com ArgoCD + observabilidade);
#     o node group calcula o max-pods com base nessa configuração ao ser criado.
#   - enableNetworkPolicy: aplica as NetworkPolicies dos manifests (default deny).
resource "aws_eks_addon" "vpc_cni" {
  cluster_name                = aws_eks_cluster.this.name
  addon_name                  = "vpc-cni"
  resolve_conflicts_on_create = "OVERWRITE"
  resolve_conflicts_on_update = "OVERWRITE"
  configuration_values = jsonencode({
    enableNetworkPolicy = "true"
    env = {
      ENABLE_PREFIX_DELEGATION = "true"
      WARM_PREFIX_TARGET       = "1"
    }
  })
  tags = var.tags
}

resource "aws_eks_addon" "this" {
  for_each = toset(["kube-proxy", "coredns", "metrics-server"])

  cluster_name                = aws_eks_cluster.this.name
  addon_name                  = each.key
  resolve_conflicts_on_create = "OVERWRITE"
  resolve_conflicts_on_update = "OVERWRITE"
  tags                        = var.tags

  # coredns e metrics-server precisam de nós para ficarem saudáveis
  depends_on = [aws_eks_node_group.apps]
}
