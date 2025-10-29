# Variables for Terraform configuration
variable "aws_region" {
  description = "AWS region for resources"
  type        = string
  default     = "us-east-1"
}

variable "project_name" {
  description = "Name of the project"
  type        = string
  default     = "dhoon"
}

variable "environment" {
  description = "Environment name"
  type        = string
  default     = "production"
}

variable "desired_count" {
  description = "Number of replicas for the ECS service"
  type        = number
  default     = 3
}

variable "cpu" {
  description = "CPU units for the task"
  type        = number
  default     = 512
}

variable "memory" {
  description = "Memory in MB for the task"
  type        = number
  default     = 1024
}

variable "container_port" {
  description = "Port the container listens on"
  type        = number
  default     = 5000
}

variable "load_balancer_port" {
  description = "Port the load balancer listens on"
  type        = number
  default     = 80
}

variable "db_type" {
  description = "Database type"
  type        = string
  default     = "sqlite"
}

variable "db_name" {
  description = "Database name"
  type        = string
  default     = "dhoon-db"
}

variable "react_app_backend_url" {
  description = "Backend URL for React app"
  type        = string
  default     = ""
}

variable "tags" {
  description = "Common tags for all resources"
  type        = map(string)
  default = {
    Project     = "dhoon"
    Environment = "production"
    ManagedBy   = "terraform"
  }
}