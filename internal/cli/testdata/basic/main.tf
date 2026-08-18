terraform {
  required_version = ">= 1.1"
}

resource "terraform_data" "example" {
  input = "tf integration fixture"
}
