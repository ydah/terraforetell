module "vpc" {
  source = "../head"
  cidr_block = "10.0.0.0/16"
}

output "ids" {
  value = module.vpc.subnet_ids
}
