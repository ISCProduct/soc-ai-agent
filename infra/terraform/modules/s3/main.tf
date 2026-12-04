resource "random_id" "suffix" {
  byte_length = 2
}

resource "aws_s3_bucket" "this" {
  bucket        = "${var.project_name}-app-${random_id.suffix.hex}"
  force_destroy = var.force_destroy

  tags = merge(var.tags, {
    Name = "${var.project_name}-app"
  })
}

resource "aws_s3_bucket_server_side_encryption_configuration" "this" {
  bucket = aws_s3_bucket.this.id

  rule {
    apply_server_side_encryption_by_default {
      sse_algorithm = "AES256"
    }
  }
}

resource "aws_s3_bucket_public_access_block" "this" {
  bucket = aws_s3_bucket.this.id

  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

resource "aws_s3_bucket_ownership_controls" "this" {
  bucket = aws_s3_bucket.this.id

  rule {
    object_ownership = "BucketOwnerEnforced"
  }
}

# 面接録画はブラウザから署名付き URL で直接 PUT する（SOCAIAGENT-830）。
# 許可するのは PUT だけ。読み出しは backend が発行する短時間 URL で、CORS は要らない。
resource "aws_s3_bucket_cors_configuration" "this" {
  count  = length(var.cors_allowed_origins) > 0 ? 1 : 0
  bucket = aws_s3_bucket.this.id

  cors_rule {
    allowed_methods = ["PUT"]
    allowed_origins = var.cors_allowed_origins
    allowed_headers = ["content-type"]
    expose_headers  = ["ETag"]
    max_age_seconds = 3000
  }
}
