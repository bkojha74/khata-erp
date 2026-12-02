$ErrorActionPreference = "Stop"

$backendDir = Join-Path $PSScriptRoot "..\backend"
$services = @(
  "tenant-service",
  "iam-service",
  "inventory-service",
  "sales-service",
  "khatabook-service",
  "reporting-service",
  "audit-service",
  "gateway-bff"
)

foreach ($svc in $services) {
  Start-Process -FilePath "powershell" -WorkingDirectory $backendDir -ArgumentList @(
    "-NoExit",
    "-Command",
    "`$Host.UI.RawUI.WindowTitle = '$svc'; go run ./services/$svc/cmd/server"
  )
}

Write-Host "Launched all 8 Khata-ERP services in separate PowerShell windows."
Write-Host "Gateway health check: curl.exe http://localhost:8080/healthz"
