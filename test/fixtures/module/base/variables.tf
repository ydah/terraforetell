variable "cidr_block" {
  type = string
  default = "10.0.0.0/16"
}

output "subnet_ids" {
  value = aws_subnet.private[*].id
}
