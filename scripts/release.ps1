param(
    [string]$Message = "Update MailGO",
    [string]$SshHost = "1panel",
    [string]$ServerDir = "/opt/1panel/apps/mailgo/mailgo",
    [string]$Repo = "z1HwanG/MailGo",
    [switch]$SkipDeploy
)

$ErrorActionPreference = "Stop"
$repoRoot = Split-Path -Parent $PSScriptRoot
Set-Location $repoRoot

Write-Host "==> [1/4] Running Go tests and JS syntax check..." -ForegroundColor Cyan
go test ./...
if ($LASTEXITCODE -ne 0) { throw "go test failed" }
node --check internal/webapi/static/app.js
if ($LASTEXITCODE -ne 0) { throw "app.js syntax check failed" }

Write-Host "==> [2/4] Committing and pushing to GitHub..." -ForegroundColor Cyan
git add -A
$dirty = git diff --cached --name-only
if ($dirty) {
    git commit -m $Message
    if ($LASTEXITCODE -ne 0) { throw "git commit failed" }
} else {
    Write-Host "No staged file changes; pushing any unpushed commits." -ForegroundColor Yellow
}
git push origin main
if ($LASTEXITCODE -ne 0) { throw "git push failed" }
$sha = (git rev-parse HEAD).Trim()
Write-Host "Pushed commit: $sha"

Write-Host "==> [3/4] Waiting for GitHub Actions build ($Repo)..." -ForegroundColor Cyan
$deadline = (Get-Date).AddMinutes(10)
Start-Sleep -Seconds 5
while ((Get-Date) -lt $deadline) {
    $headers = @{ 'User-Agent' = 'MailGO-release-script' }
    if ($env:GITHUB_TOKEN) { $headers['Authorization'] = "Bearer $($env:GITHUB_TOKEN)" }
    $resp = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/actions/runs?branch=main&event=push&per_page=5" -Headers $headers -TimeoutSec 20
    $run = $resp.workflow_runs | Where-Object { $_.head_sha -eq $sha } | Select-Object -First 1
    if ($run) {
        Write-Host "  run #$($run.id): $($run.status) $($run.conclusion)"
        if ($run.status -eq 'completed') {
            if ($run.conclusion -ne 'success') { throw "GitHub Actions failed ($($run.conclusion)): $($run.html_url)" }
            break
        }
    } else {
        Write-Host "  waiting for workflow run to be created..."
    }
    Start-Sleep -Seconds 10
    if ((Get-Date) -ge $deadline) { throw "Timed out waiting for GitHub Actions" }
}

if ($SkipDeploy) {
    Write-Host "Build succeeded. Deployment skipped (-SkipDeploy)." -ForegroundColor Green
    exit 0
}

Write-Host "==> [4/4] Deploying on $SshHost via SSH..." -ForegroundColor Cyan
ssh -o BatchMode=yes -o ServerAliveInterval=15 $SshHost "cd $ServerDir && ./update.sh"
if ($LASTEXITCODE -ne 0) { throw "Server update failed" }

ssh -o BatchMode=yes $SshHost "cd $ServerDir && docker compose ps && curl -fsS http://127.0.0.1:18080/healthz && echo ''"
if ($LASTEXITCODE -ne 0) { throw "Post-deploy health check failed" }

Write-Host "MailGO deployed and healthy ($sha)." -ForegroundColor Green
