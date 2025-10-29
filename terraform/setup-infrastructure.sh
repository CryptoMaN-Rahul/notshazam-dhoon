#!/bin/bash

# Infrastructure Setup Script for Dhoon Application
# This script initializes and applies the Terraform configuration

set -e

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

# Check if Terraform is installed
check_terraform() {
    if ! command -v terraform &> /dev/null; then
        print_error "Terraform is not installed or not in PATH"
        print_status "Please install Terraform from: https://www.terraform.io/downloads.html"
        exit 1
    fi
    print_success "Terraform is available"
}

# Check if AWS CLI is installed and configured
check_aws() {
    if ! command -v aws &> /dev/null; then
        print_error "AWS CLI is not installed or not in PATH"
        print_status "Please install AWS CLI from: https://aws.amazon.com/cli/"
        exit 1
    fi
    
    # Check if AWS credentials are configured
    if ! aws sts get-caller-identity &> /dev/null; then
        print_error "AWS credentials are not configured"
        print_status "Please run 'aws configure' to set up your credentials"
        exit 1
    fi
    
    print_success "AWS CLI is configured"
}

# Initialize Terraform
terraform_init() {
    print_status "Initializing Terraform..."
    cd terraform
    terraform init
    if [ $? -eq 0 ]; then
        print_success "Terraform initialized successfully"
    else
        print_error "Failed to initialize Terraform"
        exit 1
    fi
    cd ..
}

# Plan Terraform deployment
terraform_plan() {
    print_status "Planning Terraform deployment..."
    cd terraform
    terraform plan -out=tfplan
    if [ $? -eq 0 ]; then
        print_success "Terraform plan created successfully"
    else
        print_error "Failed to create Terraform plan"
        exit 1
    fi
    cd ..
}

# Apply Terraform configuration
terraform_apply() {
    print_status "Applying Terraform configuration..."
    cd terraform
    terraform apply tfplan
    if [ $? -eq 0 ]; then
        print_success "Infrastructure deployed successfully"
    else
        print_error "Failed to deploy infrastructure"
        exit 1
    fi
    cd ..
}

# Show outputs
show_outputs() {
    print_status "Infrastructure deployment outputs:"
    cd terraform
    echo ""
    terraform output
    cd ..
}

# Main function
main() {
    print_status "Starting infrastructure setup for Dhoon application..."
    
    check_terraform
    check_aws
    terraform_init
    terraform_plan
    
    # Ask for confirmation before applying
    echo ""
    print_warning "This will create AWS resources that may incur costs."
    read -p "Do you want to proceed with the deployment? (y/N): " -n 1 -r
    echo ""
    
    if [[ $REPLY =~ ^[Yy]$ ]]; then
        terraform_apply
        show_outputs
        
        print_success "Infrastructure setup completed!"
        print_status "You can now run ./scripts/deploy.sh to deploy your application"
    else
        print_status "Deployment cancelled"
    fi
}

# Handle script arguments
case "${1:-}" in
    "destroy")
        print_warning "This will destroy all AWS resources created by Terraform"
        read -p "Are you sure you want to destroy the infrastructure? (y/N): " -n 1 -r
        echo ""
        if [[ $REPLY =~ ^[Yy]$ ]]; then
            cd terraform
            terraform destroy
            cd ..
            print_success "Infrastructure destroyed"
        else
            print_status "Destroy cancelled"
        fi
        ;;
    "plan")
        check_terraform
        check_aws
        terraform_init
        terraform_plan
        ;;
    "apply")
        check_terraform
        check_aws
        terraform_init
        terraform_apply
        show_outputs
        ;;
    *)
        main
        ;;
esac