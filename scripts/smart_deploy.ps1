param(
  [ValidateSet("local", "docker")]
  [string]$Mode = "local",
  [switch]$BuildLocal
)

$ErrorActionPreference = "Stop"
$repoRoot = Split-Path -Parent $PSScriptRoot
$envFile = Join-Path $repoRoot ".env"

function Import-DotEnv([string]$Path) {
  if (-not (Test-Path $Path)) { return }
  Get-Content $Path | ForEach-Object {
    if ($_ -match '^\s*([^#][^=]+)=(.*)$') {
      [Environment]::SetEnvironmentVariable($matches[1].Trim(), $matches[2].Trim(), "Process")
    }
  }
}

function Test-TcpPort([string]$HostName, [int]$Port) {
  try {
    $client = New-Object System.Net.Sockets.TcpClient
    $iar = $client.BeginConnect($HostName, $Port, $null, $null)
    $ok = $iar.AsyncWaitHandle.WaitOne(800, $false)
    if ($ok -and $client.Connected) {
      $client.EndConnect($iar)
      $client.Close()
      return $true
    }
    $client.Close()
  } catch { }
  return $false
}

function Test-DockerImageExists([string]$ImageRef) {
  $prevPref = $ErrorActionPreference
  $ErrorActionPreference = "SilentlyContinue"
  try {
    docker image inspect $ImageRef *> $null
    return ($LASTEXITCODE -eq 0)
  } finally {
    $ErrorActionPreference = $prevPref
  }
}

function Ensure-ContainerOrCompose([string]$ServiceName, [string]$ComposeFile, [string]$ProfileArg, [string]$MatchPattern) {
  $running = docker ps --format "{{.Names}}" | Where-Object { $_ -match $MatchPattern }
  if ($running) {
    Write-Host "[OK] $ServiceName already running ($($running -join ', ')) - reusing."
    return
  }
  $stopped = docker ps -a --format "{{.Names}}" | Where-Object { $_ -match $MatchPattern }
  if ($stopped) {
    $first = $stopped | Select-Object -First 1
    Write-Host "[RESTART] Starting existing stopped container ${first}..."
    docker start $first | Out-Null
    return
  }
  $composeArgs = @("compose", "-f", $ComposeFile)
  if ($ProfileArg) { $composeArgs += @("--profile", $ProfileArg) }
  $composeArgs += @("up", "-d", "--pull", "missing", $ServiceName)
  Write-Host "[DEPLOY] Bringing up $ServiceName via $ComposeFile (pull only if missing)..."
  & docker @composeArgs
}

Import-DotEnv $envFile

$devCompose = Join-Path $repoRoot "infra\docker-compose.yml"
$deployCompose = Join-Path $repoRoot "infra\docker-compose.deploy.yml"

# 1. MongoDB inspection
$mongoUri = [Environment]::GetEnvironmentVariable("MONGODB_URI", "Process")
if ($mongoUri -match '^mongodb\+srv://') {
  Write-Host "[OK] MongoDB Atlas URI detected - skipping local MongoDB container."
} elseif ($mongoUri -match 'mongodb://([^:/,]+):(\d+)') {
  $mHost = $matches[1]
  $mPort = [int]$matches[2]
  if ((Test-TcpPort $mHost $mPort) -or (Test-TcpPort "127.0.0.1" $mPort)) {
    Write-Host "[OK] MongoDB already reachable at ${mHost}:${mPort} - skipping download/start."
  } else {
    Ensure-ContainerOrCompose "mongodb" $devCompose "mongo" "mongo"
  }
} elseif ((Test-TcpPort "127.0.0.1" 27017) -or (Test-TcpPort "127.0.0.1" 27018)) {
  Write-Host "[OK] Local MongoDB port already active - skipping MongoDB container."
} else {
  Ensure-ContainerOrCompose "mongodb" $devCompose "mongo" "mongo"
}

# 2. Redis inspection (deploy compose manages its own internal redis service)
$redisAddr = [Environment]::GetEnvironmentVariable("REDIS_ADDR", "Process")
$rHost = "127.0.0.1"; $rPort = 6379
if ($redisAddr -match '^([^:]+):(\d+)$') {
  $rHost = $matches[1]; $rPort = [int]$matches[2]
}
if ($Mode -eq "local") {
  if (Test-TcpPort "127.0.0.1" $rPort) {
    Write-Host "[OK] Redis already reachable on 127.0.0.1:${rPort} - reusing."
  } else {
    Ensure-ContainerOrCompose "redis" $devCompose "" "redis"
  }
  if ($rHost -eq "redis" -or $rHost -eq "localhost") {
    [Environment]::SetEnvironmentVariable("REDIS_ADDR", "127.0.0.1:${rPort}", "Process")
  }
}

# 3. Optional Pub/Sub Emulator & OTel Collector
if ([Environment]::GetEnvironmentVariable("PUBSUB_EMULATOR_HOST", "Process")) {
  if (Test-TcpPort "127.0.0.1" 8085) {
    Write-Host "[OK] Pub/Sub emulator already reachable on :8085 - reusing."
  } else {
    Ensure-ContainerOrCompose "pubsub-emulator" $devCompose "pubsub" "pubsub"
  }
}
if ([Environment]::GetEnvironmentVariable("OTEL_EXPORTER_OTLP_ENDPOINT", "Process")) {
  if (Test-TcpPort "127.0.0.1" 4317) {
    Write-Host "[OK] OTel collector already reachable on :4317 - reusing."
  } else {
    Ensure-ContainerOrCompose "otel-collector" $devCompose "otel" "otel"
  }
}

# 4. Backend Application Services
if ($Mode -eq "local") {
  Write-Host "[START] Launching 8 Go services locally with .env loaded..."
  & (Join-Path $PSScriptRoot "start_local.ps1")
  exit 0
}

if ($mongoUri -match 'mongodb://(127\.0\.0\.1|localhost)(:\d+)') {
  $dockerMongoUri = $mongoUri -replace 'mongodb://(127\.0\.0\.1|localhost)', 'mongodb://host.docker.internal'
  [Environment]::SetEnvironmentVariable("MONGODB_URI", $dockerMongoUri, "Process")
  Write-Host "[INFO] Mapped container MONGODB_URI host to host.docker.internal."
}

$dockerUser = [Environment]::GetEnvironmentVariable("DOCKERHUB_USERNAME", "Process")
if (-not $dockerUser) { $dockerUser = "bkojha" }
$tag = [Environment]::GetEnvironmentVariable("IMAGE_TAG", "Process")
if (-not $tag) { $tag = "latest" }

$services = @("tenant-service", "iam-service", "inventory-service", "khatabook-service", "sales-service", "reporting-service", "audit-service", "gateway-bff")
foreach ($svc in $services) {
  $img = "${dockerUser}/khata-erp-${svc}:${tag}"
  if ($BuildLocal) {
    Write-Host "[BUILD] Building ${img} from ./backend..."
    docker build -f (Join-Path $repoRoot "backend\Dockerfile") --build-arg "SERVICE=$svc" -t $img (Join-Path $repoRoot "backend")
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
  } elseif (Test-DockerImageExists $img) {
    Write-Host "[OK] Image ${img} already present locally - will restart/reuse without pulling."
  } else {
    Write-Host "[PULL] Missing ${img} locally - pulling from registry..."
    docker pull $img
  }
}

$webImg = "${dockerUser}/khata-erp-web:${tag}"
$gwUrl = [Environment]::GetEnvironmentVariable("NEXT_PUBLIC_GATEWAY_URL", "Process")
if (-not $gwUrl) { $gwUrl = "http://localhost:8080" }
if ($BuildLocal) {
  Write-Host "[BUILD] Building ${webImg} from ./frontend (NEXT_PUBLIC_GATEWAY_URL=${gwUrl})..."
  docker build -f (Join-Path $repoRoot "frontend\Dockerfile") --build-arg "NEXT_PUBLIC_GATEWAY_URL=$gwUrl" -t $webImg (Join-Path $repoRoot "frontend")
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
} elseif (Test-DockerImageExists $webImg) {
  Write-Host "[OK] Image ${webImg} already present locally - will restart/reuse without pulling."
} else {
  Write-Host "[PULL] Missing ${webImg} locally - pulling from registry..."
  docker pull $webImg
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
}

$redisImg = "redis:7.4-alpine"
if (Test-DockerImageExists $redisImg) {
  Write-Host "[OK] Image ${redisImg} already present locally - reusing."
} else {
  Write-Host "[PULL] Missing ${redisImg} locally - pulling from registry..."
  docker pull $redisImg
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
}

Write-Host "[UP] Starting/updating compose stack with --pull never..."
if ($BuildLocal) {
  Write-Host "[CLEAN] Removing existing service containers to prevent recreate name conflicts..."
  docker compose -f $deployCompose --env-file $envFile rm -f -s
  docker compose -f $deployCompose --env-file $envFile up -d --pull never --force-recreate
} else {
  docker compose -f $deployCompose --env-file $envFile up -d --pull never
}
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
