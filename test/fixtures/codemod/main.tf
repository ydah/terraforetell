resource "aws_s3_bucket" "logs" {
  bucket = "logs"
  acl    = "private"
}

resource "aws_s3_bucket" "other" {
  bucket = "other"
  acl    = "public-read"
}
