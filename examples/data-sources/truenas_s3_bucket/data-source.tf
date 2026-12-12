data "truenas_s3_bucket" "state" {
  name = "tofu-state"
}

output "state_dataset" {
  value = data.truenas_s3_bucket.state.dataset
}
