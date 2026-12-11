terraform {
  required_version = ">= 1.1"
}

resource "terraform_data" "example" {
  input = "tf integration fixture"
}

output "fixture_value" {
  value = terraform_data.example.output
}

output "fixture_secret" {
  value     = "not-a-real-secret"
  sensitive = true
}

output "fixture_id" {
  value = terraform_data.example.id
}
