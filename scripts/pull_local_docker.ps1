param(
    [Parameter(Mandatory = $true)]
    [string]$DockerHubUsername,
    [string]$ImageTag = "main",
    [string]$MongoUri = ""
)

$ErrorActionPreference = "Stop"

$env:DOCKERHUB_USERNAME = $DockerHubUsername
$env:IMAGE_TAG = $ImageTag
if (-not $env:ENV) { $env:ENV = "development" }
if (-not $env:JWT_SECRET) { $env:JWT_SECRET = "local-docker-jwt-secret-min-32chars!" }
if (-not $env:INTERNAL_AUTH_SECRET) { $env:INTERNAL_AUTH_SECRET = "local-docker-hmac-secret-min-32ch!" }
if (-not $env:ALLOWED_ORIGINS) { $env:ALLOWED_ORIGINS = "*" }
if ($MongoUri) { $env:MONGODB_URI = $MongoUri }

Write-Host "Pulling khata-erp images ($DockerHubUsername/*:$ImageTag) from Docker Hub..."
docker compose -f infra/docker-compose.deploy.yml pull

Write-Host "Starting khata-erp stack on local Docker Desktop..."
docker compose -f infra/docker-compose.deploy.yml up -d --remove-orphans
docker compose -f infra/docker-compose.deploy.yml ps
