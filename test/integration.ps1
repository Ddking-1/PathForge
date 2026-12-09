# PathForge ketpepteldanyos integracios teszt (ASCII only, PS 5.1 kompatibilis)
$ErrorActionPreference = "Stop"
$repo = Split-Path -Parent $PSScriptRoot
$exe = Join-Path $repo "PathForge_Portable\PathForge.exe"
$root = Join-Path $env:TEMP "PathForge_IT"
Remove-Item $root -Recurse -Force -ErrorAction SilentlyContinue
New-Item -ItemType Directory -Force -Path "$root\a", "$root\b" | Out-Null
$cacheFile = Join-Path $env:USERPROFILE "Saved Games\PathForge_Cache\routes.json"
Remove-Item $cacheFile -Force -ErrorAction SilentlyContinue

$failures = New-Object System.Collections.Generic.List[string]
function Check($cond, $msg) {
  if ($cond) { Write-Host "  OK  $msg" -ForegroundColor Green }
  else { Write-Host "  FAIL $msg" -ForegroundColor Red; $failures.Add($msg) }
}
function Get-State($port) { Invoke-RestMethod -Uri "http://127.0.0.1:$port/api/state" -TimeoutSec 5 }
function Wait-Health($port, $seconds) {
  $deadline = (Get-Date).AddSeconds($seconds)
  while ((Get-Date) -lt $deadline) {
    try {
      $h = Invoke-RestMethod -Uri "http://127.0.0.1:$port/api/health" -TimeoutSec 2
      if ($h.ok) { return $true }
    } catch { Start-Sleep -Milliseconds 300 }
  }
  return $false
}

$a = Start-Process -FilePath $exe -ArgumentList @("-name","Alpha","-web-port","18787","-data","$root\a","-no-browser","-exit-after","120","-listen","on") -PassThru
$b = Start-Process -FilePath $exe -ArgumentList @("-name","Beta","-web-port","18788","-data","$root\b","-no-browser","-exit-after","120","-listen","on") -PassThru
Write-Host "Inditva: A=$($a.Id) B=$($b.Id)"

try {
  Check (Wait-Health 18787 25) "A webes API elerheto (18787)"
  Check (Wait-Health 18788 25) "B webes API elerheto (18788)"

  $ui = Invoke-WebRequest -UseBasicParsing -Uri "http://127.0.0.1:18787/" -TimeoutSec 5
  Check ($ui.Content -match "PathForge") "WebUI HTML kiszolgalva"
  $css = Invoke-WebRequest -UseBasicParsing -Uri "http://127.0.0.1:18787/assets/app.css" -TimeoutSec 5
  Check ($css.StatusCode -eq 200 -and $css.Content -match "--accent") "Beagyazott CSS elerheto"
  $js = Invoke-WebRequest -UseBasicParsing -Uri "http://127.0.0.1:18787/assets/app.js" -TimeoutSec 5
  Check ($js.StatusCode -eq 200 -and $js.Content -match "/api/state") "Beagyazott JS elerheto"

  $deadline = (Get-Date).AddSeconds(40)
  $mutual = $false
  $aState = $null; $bState = $null
  while ((Get-Date) -lt $deadline) {
    try {
      $aState = Get-State 18787
      $bState = Get-State 18788
      $aSeesB = @($aState.peers | Where-Object { $_.name -eq "Beta" -and $_.connected }).Count -gt 0
      $bSeesA = @($bState.peers | Where-Object { $_.name -eq "Alpha" -and $_.connected }).Count -gt 0
      if ($aSeesB -and $bSeesA) { $mutual = $true; break }
    } catch {}
    Start-Sleep -Milliseconds 700
  }
  Check $mutual "Kolcsonos felderites es muxolt kapcsolat (Alpha <-> Beta)"
  if ($aState) {
    Check ($aState.name -eq "Alpha") "Felhasznalonev atkerult a state-be (Alpha)"
    Check ($aState.tcp_port -gt 0) "TCP port kiosztva ($($aState.tcp_port))"
    Check ($aState.quic_port -gt 0) "QUIC port kiosztva ($($aState.quic_port))"
    $peerBeta = $aState.peers | Where-Object { $_.name -eq "Beta" } | Select-Object -First 1
    Check ($null -ne $peerBeta -and $peerBeta.hostname) "Telemetria erkezik (hostname: $($peerBeta.hostname))"
    Check ($null -ne $peerBeta -and $peerBeta.rtt_ms -ge 0) "Ping meres mukodik ($($peerBeta.rtt_ms) ms)"
  }

  if ($bState -and $aState) {
    $alphaPort = $aState.tcp_port
    $body = @{ target = "127.0.0.1:$alphaPort"; name = "Alpha-tipp" } | ConvertTo-Json
    $hint = Invoke-RestMethod -Uri "http://127.0.0.1:18788/api/hint" -Method Post -Body $body -ContentType "application/json" -TimeoutSec 5
    Check ($hint.ok -eq $true) "VIP tipp elfogadva a WebUI API-n"
    Start-Sleep -Seconds 2
    $bState2 = Get-State 18788
    $hasManual = @($bState2.hints | Where-Object { $_.source -eq "manual" }).Count -gt 0
    Check $hasManual "A tipp bekerult a tipp-listaba"
    $hasRoute = @($bState2.routes | Where-Object { $_.protocol -eq "manual hint" }).Count -gt 0
    Check $hasRoute "A tipp azonnali utvonal-probat inditott"

    $body2 = @{ target = "localhost:$alphaPort"; name = "Hostname-tipp" } | ConvertTo-Json
    $hint2 = Invoke-RestMethod -Uri "http://127.0.0.1:18788/api/hint" -Method Post -Body $body2 -ContentType "application/json" -TimeoutSec 5
    Check ($hint2.ok -eq $true) "Hosztneves tipp elfogadva (localhost)"
    Start-Sleep -Seconds 1
    $bState3 = Get-State 18788
    $hasLocal = @($bState3.hints | Where-Object { $_.ip -eq "127.0.0.1" -and $_.name -eq "Hostname-tipp" }).Count -gt 0
    Check $hasLocal "A hosztnev feloldodott 127.0.0.1-re"
  }

  Start-Sleep -Seconds 1
  Check (Test-Path $cacheFile) "routes.json letrejott: $cacheFile"
  if (Test-Path $cacheFile) {
    $cache = Get-Content $cacheFile -Raw | ConvertFrom-Json
    Check (@($cache.routes | Where-Object { $_.success }).Count -gt 0) "Sikeres utvonal mentve a gyorsitotarba"
    $names = @($cache.routes[0].PSObject.Properties.Name)
    Check (($names -contains "protocol") -and ($names -contains "rtt_ms")) "Cache mezo: protocol, addr, port, rtt_ms"
  }

  $wrongStatus = 0
  try {
    Invoke-RestMethod -Uri "http://127.0.0.1:18787/api/admin/login" -Method Post -Body '{"key":"rossz"}' -ContentType "application/json" -TimeoutSec 5 | Out-Null
  } catch {
    $wrongStatus = $_.Exception.Response.StatusCode.value__
  }
  Check ($wrongStatus -eq 401) "Hibas admin kulcs elutasitva (401)"

  $adminKey = $env:PF_ADMIN_KEY
  $token = ""
  if (-not $adminKey) {
    Write-Host "  SKIP privat kulcs teszt: allitsd be a PF_ADMIN_KEY kornyezeti valtozot" -ForegroundColor Yellow
  } else {
    $loginBody = @{ key = $adminKey } | ConvertTo-Json
    $login = Invoke-RestMethod -Uri "http://127.0.0.1:18787/api/admin/login" -Method Post -Body $loginBody -ContentType "application/json" -TimeoutSec 5
    $token = $login.token
    Check ([bool]$token) "Privat admin kulcs elfogadva, token kiadva"
    $adminState = Invoke-RestMethod -Uri "http://127.0.0.1:18787/api/state" -Headers @{ "X-Admin-Token" = $token } -TimeoutSec 5
    Check ($adminState.is_admin -eq $true) "Admin token ervenyes a state lekerdezesben"
    Check ($adminState.admin_ttl -gt 0) "Admin token TTL beallitva ($($adminState.admin_ttl) s)"
  }
  $adminState = Invoke-RestMethod -Uri "http://127.0.0.1:18787/api/state" -Headers @{ "X-Admin-Token" = $token } -TimeoutSec 5
  Check ($adminState.is_admin -eq $true) "Admin token ervenyes a state lekerdezesben"
  Check ($adminState.admin_ttl -gt 0) "Admin token TTL beallitva ($($adminState.admin_ttl) s)"

  if ($peerBeta -and $token) {
    $roleBody = @{ peer_id = $peerBeta.id; enabled = $true } | ConvertTo-Json
    $role = Invoke-RestMethod -Uri "http://127.0.0.1:18787/api/admin/role" -Method Post -Headers @{ "X-Admin-Token" = $token } -Body $roleBody -ContentType "application/json" -TimeoutSec 5
    Check ($role.ok -eq $true) "Game Admin jog kiosztva a Beta peernek"
  }

  $bId = $null
  if ($aState) { $bId = ($aState.peers | Where-Object { $_.name -eq "Beta" } | Select-Object -First 1).id }
  if ($bId -and $token) {
    $kickBody = @{ peer_id = $bId; reason = "integracios teszt" } | ConvertTo-Json
    $kick = Invoke-RestMethod -Uri "http://127.0.0.1:18787/api/admin/kick" -Method Post -Headers @{ "X-Admin-Token" = $token } -Body $kickBody -ContentType "application/json" -TimeoutSec 5
    Check ($kick.ok -eq $true) "Kliens kirugasa mukodik"
    Start-Sleep -Seconds 1
    $after = Get-State 18787
    Check (@($after.blocked | Where-Object { $_.id -eq $bId }).Count -gt 0) "A kirugott peer 5 percre kitiltva"
  }
} finally {
  foreach ($p in @($a, $b)) {
    if ($p -and -not $p.HasExited) { Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue }
  }
}

Write-Host ""
if ($failures.Count -eq 0) { Write-Host "MINDEN INTEGRACIOS ELLENORZES SIKERES" -ForegroundColor Green; exit 0 }
Write-Host "SIKERTELEN: $($failures.Count)" -ForegroundColor Red
$failures | ForEach-Object { Write-Host " - $_" -ForegroundColor Red }
exit 1

