# Dhoon Application - AWS ECS/ECR Deployment

This directory contains Terraform configuration for deploying the Dhoon application to AWS using ECS (Elastic Container Service) and ECR (Elastic Container Registry).

## Architecture Overview

The deployment creates the following AWS resources:

- **VPC** with public and private subnets across 2 availability zones
- **Application Load Balancer** for distributing traffic
- **ECS Cluster** running on Fargate with 3 replicas
- **ECR Repository** for storing Docker images
- **Security Groups** for network access control
- **IAM Roles** for ECS task execution
- **CloudWatch Log Groups** for application logging

## Cost Estimation

With the default configuration (3 replicas, 0.5 vCPU, 1GB RAM each):
- **ECS Fargate**: ~$0.04 per hour per task × 3 tasks = ~$0.12/hour
- **Application Load Balancer**: ~$0.025/hour
- **NAT Gateways**: ~$0.045/hour × 2 = ~$0.09/hour
- **Data Transfer**: Variable based on usage
- **Total estimated cost**: ~$0.235/hour (~$173/month)

This fits within your $0.6-1$ per hour budget requirement.

## Prerequisites

1. **AWS CLI** installed and configured with appropriate permissions
2. **Terraform** installed (version >= 1.0)
3. **Docker** installed for building images
4. **AWS Credentials** configured with permissions for:
   - ECS, ECR, VPC, ALB, IAM, CloudWatch, EC2

## Quick Start

### 1. Set up infrastructure

```bash
# Run the infrastructure setup script
./scripts/setup-infrastructure.sh
```

This script will:
- Initialize Terraform
- Create a deployment plan
- Ask for confirmation
- Deploy all AWS resources

### 2. Deploy the application

```bash
# Build and deploy the application
./scripts/deploy.sh
```

This script will:
- Build the Docker image
- Push it to ECR
- Update the ECS service with the new image

## Manual Deployment Steps

If you prefer to run commands manually:

### 1. Initialize Terraform

```bash
cd terraform
terraform init
```

### 2. Create terraform.tfvars

```bash
cp terraform.tfvars.example terraform.tfvars
```

Edit `terraform.tfvars` to customize your deployment.

### 3. Plan and Apply

```bash
terraform plan
terraform apply
```

### 4. Build and Push Docker Image

```bash
# Get ECR repository URL
ECR_URL=$(terraform output -raw ecr_repository_url)

# Login to ECR
aws ecr get-login-password --region us-east-1 | docker login --username AWS --password-stdin $ECR_URL

# Build and push image
docker build -t dhoon .
docker tag dhoon:latest $ECR_URL:latest
docker push $ECR_URL:latest
```

### 5. Update ECS Service

```bash
# Force new deployment
aws ecs update-service \
  --cluster dhoon-cluster \
  --service dhoon-service \
  --force-new-deployment
```

## Configuration Variables

| Variable | Description | Default |
|----------|-------------|---------|
| `aws_region` | AWS region | `us-east-1` |
| `project_name` | Project name | `dhoon` |
| `desired_count` | Number of replicas | `3` |
| `cpu` | CPU units (1024 = 1 vCPU) | `512` |
| `memory` | Memory in MB | `1024` |
| `container_port` | Application port | `5000` |

## Accessing the Application

After deployment, get the application URL:

```bash
cd terraform
terraform output application_url
```

## Monitoring and Logs

View application logs in CloudWatch:

```bash
aws logs tail /ecs/dhoon --follow
```

## Scaling

To change the number of replicas:

1. Update `desired_count` in `terraform.tfvars`
2. Apply changes: `terraform apply`

## Cleanup

To destroy all resources:

```bash
./scripts/setup-infrastructure.sh destroy
```

Or manually:

```bash
cd terraform
terraform destroy
```

## Troubleshooting

### Common Issues

1. **ECR Login Issues**: Ensure AWS CLI is configured and you have ECR permissions
2. **ECS Service Not Starting**: Check CloudWatch logs for container errors
3. **Load Balancer 503 Errors**: Verify health check path and container port
4. **Resource Limits**: Increase CPU/memory if application is crashing

### Useful Commands

```bash
# Check ECS service status
aws ecs describe-services --cluster dhoon-cluster --services dhoon-service

# View recent logs
aws logs tail /ecs/dhoon --since 1h

# Check container health
aws ecs describe-tasks --cluster dhoon-cluster --tasks $(aws ecs list-tasks --cluster dhoon-cluster --service dhoon-service --query 'taskArns[0]' --output text)
```

## Security Considerations

- ECS tasks run in private subnets
- Security groups restrict access to necessary ports only
- IAM roles follow principle of least privilege
- Application Load Balancer provides SSL termination capability
- ECR repository scanning enabled for vulnerability detection

## High Availability

- Resources distributed across 2 availability zones
- Auto-scaling group maintains desired number of tasks
- Application Load Balancer performs health checks
- Failed tasks are automatically replaced