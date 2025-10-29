#!/bin/bash

# Dhoon Application Deployment Script
# This script builds and pushes the Docker image to ECR, then updates the ECS service

set -e

# Configuration
PROJECT_NAME="dhoon"
AWS_REGION=${AWS_REGION:-us-east-1}
IMAGE_TAG=${IMAGE_TAG:-latest}

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

# Function to print colored output
print_status() {
    echo -e "${BLUE}[INFO]${NC} $1"
}

print_success() {
    echo -e "${GREEN}[SUCCESS]${NC} $1"
}

print_warning() {
    echo -e "${YELLOW}[WARNING]${NC} $1"
}

print_error() {
    echo -e "${RED}[ERROR]${NC} $1"
}

# Check if required tools are installed
check_dependencies() {
    print_status "Checking dependencies..."
    
    if ! command -v docker &> /dev/null; then
        print_error "Docker is not installed or not in PATH"
        exit 1
    fi
    
    if ! command -v aws &> /dev/null; then
        print_error "AWS CLI is not installed or not in PATH"
        exit 1
    fi
    
    if ! command -v terraform &> /dev/null; then
        print_error "Terraform is not installed or not in PATH"
        exit 1
    fi
    
    print_success "All dependencies are available"
}

# Get AWS account ID
get_aws_account_id() {
    AWS_ACCOUNT_ID=$(aws sts get-caller-identity --query Account --output text)
    if [ $? -ne 0 ]; then
        print_error "Failed to get AWS account ID. Please check your AWS credentials."
        exit 1
    fi
    print_status "AWS Account ID: $AWS_ACCOUNT_ID"
}

# Login to ECR
ecr_login() {
    print_status "Logging in to Amazon ECR..."
    aws ecr get-login-password --region $AWS_REGION | docker login --username AWS --password-stdin $AWS_ACCOUNT_ID.dkr.ecr.$AWS_REGION.amazonaws.com
    if [ $? -eq 0 ]; then
        print_success "Successfully logged in to ECR"
    else
        print_error "Failed to login to ECR"
        exit 1
    fi
}

# Build Docker image
build_image() {
    print_status "Building Docker image..."
    
    # Get the load balancer DNS name from Terraform output
    REACT_APP_BACKEND_URL=$(cd terraform && terraform output -raw application_url 2>/dev/null || echo "")
    
    if [ -z "$REACT_APP_BACKEND_URL" ]; then
        print_warning "Could not get load balancer URL from Terraform. Using placeholder."
        REACT_APP_BACKEND_URL="http://placeholder-url"
    fi
    
    print_status "Building with REACT_APP_BACKEND_URL: $REACT_APP_BACKEND_URL"
    
    docker build \
        --build-arg REACT_APP_BACKEND_URL=$REACT_APP_BACKEND_URL \
        -t $PROJECT_NAME:$IMAGE_TAG \
        -t $PROJECT_NAME:latest \
        .
    
    if [ $? -eq 0 ]; then
        print_success "Docker image built successfully"
    else
        print_error "Failed to build Docker image"
        exit 1
    fi
}

# Tag and push image to ECR
push_image() {
    print_status "Tagging and pushing image to ECR..."
    
    ECR_REPOSITORY_URL="$AWS_ACCOUNT_ID.dkr.ecr.$AWS_REGION.amazonaws.com/$PROJECT_NAME-repo"
    
    # Tag the image for ECR
    docker tag $PROJECT_NAME:$IMAGE_TAG $ECR_REPOSITORY_URL:$IMAGE_TAG
    docker tag $PROJECT_NAME:latest $ECR_REPOSITORY_URL:latest
    
    # Push to ECR
    docker push $ECR_REPOSITORY_URL:$IMAGE_TAG
    docker push $ECR_REPOSITORY_URL:latest
    
    if [ $? -eq 0 ]; then
        print_success "Image pushed to ECR successfully"
    else
        print_error "Failed to push image to ECR"
        exit 1
    fi
}

# Update ECS service
update_ecs_service() {
    print_status "Updating ECS service..."
    
    # Get cluster and service names from Terraform output
    CLUSTER_NAME=$(cd terraform && terraform output -raw ecs_cluster_name 2>/dev/null || echo "$PROJECT_NAME-cluster")
    SERVICE_NAME=$(cd terraform && terraform output -raw ecs_service_name 2>/dev/null || echo "$PROJECT_NAME-service")
    
    # Force new deployment
    aws ecs update-service \
        --cluster $CLUSTER_NAME \
        --service $SERVICE_NAME \
        --force-new-deployment \
        --region $AWS_REGION
    
    if [ $? -eq 0 ]; then
        print_success "ECS service update initiated"
        print_status "Waiting for service to stabilize..."
        
        aws ecs wait services-stable \
            --cluster $CLUSTER_NAME \
            --services $SERVICE_NAME \
            --region $AWS_REGION
        
        if [ $? -eq 0 ]; then
            print_success "ECS service is now stable with the new image"
        else
            print_warning "Service deployment may still be in progress. Check AWS console for status."
        fi
    else
        print_error "Failed to update ECS service"
        exit 1
    fi
}

# Main deployment process
main() {
    print_status "Starting deployment of $PROJECT_NAME application..."
    
    check_dependencies
    get_aws_account_id
    ecr_login
    build_image
    push_image
    update_ecs_service
    
    print_success "Deployment completed successfully!"
    
    # Show application URL
    if [ -f "terraform/terraform.tfstate" ]; then
        APP_URL=$(cd terraform && terraform output -raw application_url 2>/dev/null || echo "")
        if [ ! -z "$APP_URL" ]; then
            print_success "Application is available at: $APP_URL"
        fi
    fi
}

# Run main function
main "$@"