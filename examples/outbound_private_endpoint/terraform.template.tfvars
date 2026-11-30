auth_token      = "<v4-api-key-secret>"
organization_id = "<organization_id>"
project_id      = "<project_id>"
cluster_id      = "<cluster_id>"

outbound_private_endpoint = {
  name = "cng-prod"
  # Use the form for your cluster's cloud:
  #   AWS:   "com.amazonaws.vpce.us-east-1.vpce-svc-0123456789abcdef0"
  #   GCP:   "projects/acme-network/regions/us-east1/serviceAttachments/cng-gateway"
  #   Azure: "cng-gateway.4f5e6d7c-1a2b-3c4d-5e6f-7a8b9c0d1e2f.eastus.azure.privatelinkservice"
  service_name = "com.amazonaws.vpce.us-east-1.vpce-svc-0123456789abcdef0"
  # Leave hostname out to have one assigned: by AWS on AWS, by Capella on GCP and Azure.
  hostname = "cng.acme.example.com"
}
