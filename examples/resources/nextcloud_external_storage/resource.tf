# An S3 bucket mounted for one team, using the pod's IAM role (IRSA / EKS
# Pod Identity): no access_key, so Nextcloud uses the AWS default
# credential chain.
resource "nextcloud_external_storage" "projects" {
  mount_point = "/Projects"

  s3 = {
    bucket   = aws_s3_bucket.projects.id
    hostname = "s3.eu-west-1.amazonaws.com"
    region   = "eu-west-1"

    # Smaller parts for multi-GB uploads behind a proxy.
    timeout          = 60
    upload_part_size = 104857600
  }

  applicable_groups = ["projects"]
  enable_sharing    = true # needed to share sub-folders with nextcloud_share
}

# The same with static credentials (e.g. MinIO).
resource "nextcloud_external_storage" "archive" {
  mount_point = "/Archive"

  s3 = {
    bucket         = "archive"
    hostname       = "minio.example.com"
    use_path_style = true

    access_key            = "nextcloud-archive"
    secret_key_wo         = var.archive_secret_key
    secret_key_wo_version = 1 # bump to rotate the secret
  }

  applicable_groups = ["archivists"]
  read_only         = true
}

# A NAS export (NFS) mounted into the Nextcloud pod at /mnt/nas.
resource "nextcloud_external_storage" "nas" {
  mount_point      = "/NAS"
  local            = { datadir = "/mnt/nas" }
  applicable_users = ["alice", "bob"]
}
