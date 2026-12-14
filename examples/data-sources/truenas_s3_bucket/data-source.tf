data "truenas_s3_bucket" "media" {
  name = "media"
}

output "media_dataset" {
  value = data.truenas_s3_bucket.media.dataset
}
