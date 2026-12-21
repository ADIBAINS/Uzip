resource "aws_iam_openid_connect_provider" "github" {
  count           = var.github_repository == "" || !var.manage_release_resources ? 0 : 1
  url             = "https://token.actions.githubusercontent.com"
  client_id_list  = ["sts.amazonaws.com"]
  thumbprint_list = ["6938fd4d98bab03faadb97b34396831e3780aea1"]
  tags            = local.tags
}

data "aws_iam_policy_document" "github_assume" {
  count = var.github_repository == "" || !var.manage_release_resources ? 0 : 1
  statement {
    actions = ["sts:AssumeRoleWithWebIdentity"]
    principals {
      type        = "Federated"
      identifiers = [aws_iam_openid_connect_provider.github[0].arn]
    }
    condition {
      test     = "StringEquals"
      variable = "token.actions.githubusercontent.com:aud"
      values   = ["sts.amazonaws.com"]
    }
    condition {
      test     = "StringEquals"
      variable = "token.actions.githubusercontent.com:sub"
      values   = ["repo:${var.github_repository}:ref:refs/heads/main"]
    }
  }
}

resource "aws_iam_role" "github_actions" {
  count              = var.github_repository == "" || !var.manage_release_resources ? 0 : 1
  name               = "${local.name}-github-actions"
  assume_role_policy = data.aws_iam_policy_document.github_assume[0].json
  tags               = local.tags
}

resource "aws_iam_role_policy" "github_actions" {
  count = var.github_repository == "" || !var.manage_release_resources ? 0 : 1
  role  = aws_iam_role.github_actions[0].id
  name  = "ecr-release"
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect   = "Allow"
        Action   = ["ecr:GetAuthorizationToken"]
        Resource = "*"
      },
      {
        Effect = "Allow"
        Action = [
          "ecr:BatchCheckLayerAvailability",
          "ecr:GetDownloadUrlForLayer",
          "ecr:BatchGetImage",
          "ecr:InitiateLayerUpload",
          "ecr:UploadLayerPart",
          "ecr:CompleteLayerUpload",
          "ecr:PutImage"
        ]
        Resource = [for repository in aws_ecr_repository.services : repository.arn]
      }
    ]
  })
}

output "github_actions_role_arn" {
  value = var.github_repository == "" || !var.manage_release_resources ? null : aws_iam_role.github_actions[0].arn
}

data "aws_caller_identity" "current" {}

resource "aws_iam_role" "restore_drill" {
  count = var.github_repository != "" && var.environment == "production" ? 1 : 0
  name  = "${local.name}-restore-drill"
  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow"
      Action    = "sts:AssumeRoleWithWebIdentity"
      Principal = { Federated = "arn:aws:iam::${data.aws_caller_identity.current.account_id}:oidc-provider/token.actions.githubusercontent.com" }
      Condition = { StringEquals = {
        "token.actions.githubusercontent.com:aud" = "sts.amazonaws.com"
        "token.actions.githubusercontent.com:sub" = "repo:${var.github_repository}:environment:production"
      } }
    }]
  })
  depends_on = [aws_iam_openid_connect_provider.github]
  tags       = local.tags
}

resource "aws_iam_role_policy" "restore_drill" {
  count = length(aws_iam_role.restore_drill)
  role  = aws_iam_role.restore_drill[0].id
  name  = "private-restore-drill"
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      { Effect = "Allow", Action = ["rds:DescribeDBInstances"], Resource = "*" },
      { Effect = "Allow", Action = ["secretsmanager:GetSecretValue"], Resource = aws_secretsmanager_secret.application.arn },
      {
        Effect   = "Allow", Action = ["rds:RestoreDBInstanceToPointInTime"]
        Resource = [aws_db_instance.postgres.arn, "${aws_db_instance.postgres.arn}-restore-drill-*", aws_db_subnet_group.main.arn]
      },
      { Effect = "Allow", Action = ["rds:DeleteDBInstance"], Resource = "${aws_db_instance.postgres.arn}-restore-drill-*" }
    ]
  })
}

output "restore_drill_role_arn" {
  value = try(aws_iam_role.restore_drill[0].arn, null)
}
