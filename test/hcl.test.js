import assert from "node:assert/strict";
import test from "node:test";
import { parseHCLRoot, parseHCLText } from "../src/hcl.js";

test("parses resources, module calls, variables, and references", () => {
  const model = parseHCLText(`
terraform {
  required_providers {
    aws = {
      source = "hashicorp/aws"
      version = ">= 5.0.0"
    }
  }
}

resource "aws_s3_bucket" "logs" {
  bucket = var.bucket
  acl = "private"
}

module "vpc" {
  source = "app.terraform.io/acme/vpc/aws"
  version = "2.9.0"
}

output "bucket_id" {
  value = aws_s3_bucket.logs.id
}
`);

  assert.equal(model.requiredProviders.aws.source, "registry.terraform.io/hashicorp/aws");
  assert.equal(model.resources[0].address, "aws_s3_bucket.logs");
  assert.deepEqual(model.resources[0].attributes, ["bucket", "acl"]);
  assert.equal(model.modules[0].version, "2.9.0");
  assert.deepEqual(model.outputs.bucket_id.references, ["aws_s3_bucket.logs"]);
});

test("parses fixture root", () => {
  const model = parseHCLRoot("test/fixtures/schema/root");
  assert.equal(model.resources[0].type, "aws_s3_bucket");
  assert(model.resources[0].attributes.includes("acl"));
});
