# --- CONFIGURATION ---
$ImageName    = "basana"        # the image to build
$ContainerName = $ImageName            # the running container to replace (change if it has another name in Dockhand)
# Resolve the output directory relative to the script's execution path before changing directories
$OutputDir    = [System.IO.Path]::GetFullPath(".\_docker-build")
$MaxRetries   = 40     # Max checks for the engine to become ready
$SleepSeconds = 3      # Seconds between checks

$WasStartedByScript = $false
$ExitCode = 0

# --- OPTIONAL: SEND + REDEPLOY ON YOUR DOCKER HOST (you choose which steps to run each time) ---
$LocalHost     = "192.168.0.223"     # Docker host on the LAN (tried first)
$RemoteHost    = "10.100.0.223"      # same Docker host over the VPN (tried second)
$DeployHost    = $null               # filled in by the auto-detect below (the host Dockhand manages)
$DeployMode    = $null               # 'local' or 'remote', set by the auto-detect
$DeployUser    = "root"
$DeployPort    = 22
$HealthWaitSec = 90                         # how long to wait for the new container to be healthy before rolling back

# --- OPTIONAL: COMMIT + PUSH TO GIT (step 4, asked each run, default No) ---
$GitCommitPrefix = "v"      # commit message = this + the version in $ImageName\version.go, e.g. v0.10.1

function Test-DockerEngine {
    docker info *> $null
    return ($LASTEXITCODE -eq 0)
}

# True if the host answers a ping, or (when ICMP is blocked, e.g. over the VPN) accepts a TCP connection on the SSH port.
function Test-HostUp([string]$Addr) {
    try {
        $ping = New-Object System.Net.NetworkInformation.Ping
        if ($ping.Send($Addr, 1500).Status -eq 'Success') { return $true }
    } catch { }
    $tcp = $null
    try {
        $tcp = New-Object System.Net.Sockets.TcpClient
        $iar = $tcp.BeginConnect($Addr, $DeployPort, $null, $null)
        return ($iar.AsyncWaitHandle.WaitOne(1500) -and $tcp.Connected)
    } catch { return $false }
    finally { if ($tcp) { $tcp.Close() } }
}

# Short git commit (with -dirty if there are uncommitted changes), or "unknown".
# Stamped into the server and UI so Admin -> Health -> Builds can tell builds apart.
function Get-GitCommit {
    try {
        $c = git rev-parse --short HEAD 2>$null
        if ($LASTEXITCODE -ne 0 -or -not $c) { return "unknown" }
        # Build output (the saved image in _docker-build, the _changes zips) is not source, so it never counts as "dirty".
        $dirty = git status --porcelain -- . ":(exclude)_docker-build" ":(exclude)_changes" 2>$null
        if ($dirty) { return "$c-dirty" }
        return "$c"
    } catch {
        return "unknown"
    }
}

# The release number, read from $ImageName\version.go (const Version = "x.y.z"). $null if it can't be found.
function Get-AppVersion {
    $f = Join-Path $ImageName "version.go"
    if (-not (Test-Path -LiteralPath $f)) { return $null }
    $m = Select-String -LiteralPath $f -Pattern 'Version\s*=\s*"([^"]+)"' | Select-Object -First 1
    if ($m) { return $m.Matches[0].Groups[1].Value }
    return $null
}

# True when git is installed and this folder is inside a git repository.
function Test-GitRepo {
    try { git rev-parse --is-inside-work-tree *> $null; return ($LASTEXITCODE -eq 0) }
    catch { return $false }
}

# Commit everything with the given message (local only; Invoke-GitPush sends it).
function Invoke-GitCommit([string]$Message) {
    Write-Host "`nCommitting to git as '$Message' ..." -ForegroundColor Cyan
    git add -A
    if ($LASTEXITCODE -ne 0) { throw "git add failed (exit code $LASTEXITCODE)" }
    $pending = git status --porcelain
    if (-not $pending) { Write-Host "Nothing new to commit (working tree is clean)." -ForegroundColor Gray; return }
    git commit -m $Message
    if ($LASTEXITCODE -ne 0) { throw "git commit failed (exit code $LASTEXITCODE)" }
}

# Push the current branch. (If an earlier run committed but could not push, that commit goes up too.)
function Invoke-GitPush {
    Write-Host "`nPushing to git ..." -ForegroundColor Cyan
    git rev-parse --abbrev-ref --symbolic-full-name '@{u}' *> $null
    if ($LASTEXITCODE -eq 0) { git push } else { git push -u origin HEAD }   # no upstream yet: set it up
    if ($LASTEXITCODE -ne 0) { throw "git push failed (exit code $LASTEXITCODE). The commit is saved locally; run 'git push' when you are ready." }
    Write-Host "Pushed '$CommitMessage' to git." -ForegroundColor Green
}

# ======================================================================================
#  Remote helpers (OpenSSH that ships with Windows). The password is asked once per run,
#  kept only in this process's environment, and cleared again at the end.
# ======================================================================================
$SshCommon = @('-o','StrictHostKeyChecking=accept-new','-o','PubkeyAuthentication=no',
               '-o','PreferredAuthentications=password,keyboard-interactive','-o','NumberOfPasswordPrompts=1','-o','ConnectTimeout=10')

function Start-SshSession {
    Get-Command ssh -ErrorAction Stop | Out-Null
    $sec = Read-Host "Password for $DeployUser@$DeployHost (not stored)" -AsSecureString
    $script:AskPass = Join-Path $env:TEMP "rb-askpass-$PID.cmd"
    Set-Content -LiteralPath $script:AskPass -Encoding ASCII -Value '@powershell -NoProfile -NonInteractive -Command "Write-Output $env:RB_SSH_PW"'
    $env:RB_SSH_PW = [System.Net.NetworkCredential]::new('', $sec).Password
    $env:SSH_ASKPASS = $script:AskPass
    $env:SSH_ASKPASS_REQUIRE = 'force'   # make ssh use the helper above instead of prompting for every command
    $env:DISPLAY = "${ImageName}:0"    # any non-empty value works: only older OpenSSH needs DISPLAY set before it will use SSH_ASKPASS
}
function Stop-SshSession {
    foreach ($v in 'RB_SSH_PW','SSH_ASKPASS','SSH_ASKPASS_REQUIRE','DISPLAY') { Remove-Item "Env:$v" -ErrorAction SilentlyContinue }
    if ($script:AskPass) { Remove-Item -LiteralPath $script:AskPass -Force -ErrorAction SilentlyContinue }
}
function Invoke-Ssh([string]$Cmd) {
    $out = & ssh @SshCommon -p $DeployPort "$DeployUser@$DeployHost" $Cmd
    if ($LASTEXITCODE -ne 0) { throw "ssh command failed (exit $LASTEXITCODE): $Cmd" }
    return $out
}
# Log in once with the password before doing real work, so a wrong password / unreachable host fails fast and loudly.
function Test-SshLogin {
    Write-Host "`nConnecting to ${DeployUser}@${DeployHost}:$DeployPort ..." -ForegroundColor Cyan
    # (no double quotes inside the remote command: Windows PowerShell strips them when starting ssh.exe)
    $r = & ssh @SshCommon -p $DeployPort "$DeployUser@$DeployHost" "echo connected; docker version --format '{{.Server.Version}}'"
    $r | ForEach-Object { Write-Host "  $_" }
    if ($LASTEXITCODE -ne 0) { throw "could not log in to ${DeployUser}@${DeployHost} (exit code $LASTEXITCODE). Check the address, that SSH password login for root is allowed on the host, and the password." }
}
function ConvertTo-ShQuote([string]$s) { "'" + $s.Replace("'", "'\''") + "'" }
function Get-Props($o) { if ($null -eq $o) { @() } else { @($o.PSObject.Properties) } }
function ConvertTo-JsonKey($x) { if ($null -eq $x) { 'null' } else { ConvertTo-Json -Compress -InputObject @($x) -Depth 6 } }

# STAGE 1: stream the saved image straight into "docker load" on the host over SSH.
# Nothing is written to the server's disk (no tar file to clean up).
function Send-ImageToHost {
    $mb = [math]::Round((Get-Item -LiteralPath $TarPath).Length / 1MB)
    Write-Host "`nStage 1: sending $ImageName ($mb MB) to ${DeployUser}@${DeployHost} and loading it into Docker ..." -ForegroundColor Cyan
    $sshArgs = ($SshCommon + @('-p', $DeployPort, "$DeployUser@$DeployHost", 'docker load')) -join ' '
    # cmd's "<" keeps the binary file intact (PowerShell's pipeline would not). Run from the file's folder with its plain
    # name so the command has no nested quotes (the path contains spaces, and quoting through cmd is fragile).
    Push-Location (Split-Path -Parent $TarPath)
    try { cmd /c "ssh $sshArgs < $(Split-Path -Leaf $TarPath)" }
    finally { Pop-Location }
    if ($LASTEXITCODE -ne 0) { throw "sending / loading the image failed (exit code $LASTEXITCODE)" }
    Write-Host "Image loaded on the server." -ForegroundColor Green
}

# Make sure $ContainerName is really a CONTAINER (plain "docker inspect NAME" also matches images and would
# silently return the image). If it isn't found, list what is on the host and let you pick.
function Select-Container {
    $name = $ContainerName
    & ssh @SshCommon -p $DeployPort "$DeployUser@$DeployHost" "docker container inspect --format '{{.Name}}' $(ConvertTo-ShQuote $name)" 2>$null | Out-Null
    if ($LASTEXITCODE -eq 0) { return $name }
    Write-Host "There is no container called '$name' on $DeployHost. Containers there:" -ForegroundColor Yellow
    $rows = @(Invoke-Ssh "docker ps -a --format '{{.Names}}|{{.Image}}|{{.Status}}'")
    $names = @()
    for ($i = 0; $i -lt $rows.Count; $i++) {
        $p = "$($rows[$i])".Split('|'); $names += $p[0]
        Write-Host ("  {0,2}. {1}   ({2}; {3})" -f ($i + 1), $p[0], $p[1], $p[2])
    }
    $pick = "$(Read-Host "Which one should be redeployed? (number or name, Enter = cancel)")".Trim()
    if (-not $pick) { throw "no container chosen" }
    $chosen = if ($pick -match '^\d+$' -and [int]$pick -ge 1 -and [int]$pick -le $names.Count) { $names[[int]$pick - 1] } else { $pick }
    Write-Host "Using '$chosen'. (Set `$ContainerName = `"$chosen`" at the top of the script to skip this.)" -ForegroundColor Gray
    return $chosen
}

# STAGE 2: recreate the running container EXACTLY as it is now
# (same ports, volumes, env, network, restart policy, labels...) but on the new image.
# The old container is kept (stopped, renamed) until the new one is healthy, and put back if it fails.
function Invoke-Redeploy {
    Write-Host "`nStage 2: redeploying on $DeployHost ..." -ForegroundColor Cyan
    $ContainerName = Select-Container      # (a local copy: only this function sees the picked name)

    Write-Host "Reading the current settings of '$ContainerName' ..." -ForegroundColor Cyan
    $c   = @((Invoke-Ssh "docker container inspect $(ConvertTo-ShQuote $ContainerName)") -join "`n" | ConvertFrom-Json)[0]
    if (-not $c.Image -or -not $c.Config) { throw "'$ContainerName' did not return container settings" }
    $img = @((Invoke-Ssh "docker image inspect $(ConvertTo-ShQuote $c.Image)") -join "`n" | ConvertFrom-Json)[0]
    $cfg = $c.Config; $hc = $c.HostConfig; $icfg = $img.Config
    $short = $c.Id.Substring(0, 12)
    $a = New-Object System.Collections.Generic.List[string]
    $after = New-Object System.Collections.Generic.List[string]   # commands that run after "create"

    # environment: only what was set on the container, not what the old image baked in (e.g. the old BUILD_TIME)
    $imgEnv = @($icfg.Env)
    foreach ($e in @($cfg.Env)) { if ($e -and ($imgEnv -notcontains $e)) { $a.Add('-e'); $a.Add($e) } }
    # labels (keeps compose / Dockhand stack labels so it stays in its stack)
    $imgLabels = $icfg.Labels
    foreach ($p in Get-Props $cfg.Labels) {
        $same = $imgLabels -and ($imgLabels.PSObject.Properties.Name -contains $p.Name) -and ($imgLabels.($p.Name) -eq $p.Value)
        if (-not $same) { $a.Add('--label'); $a.Add("$($p.Name)=$($p.Value)") }
    }
    # published ports
    foreach ($p in Get-Props $hc.PortBindings) {
        foreach ($b in @($p.Value)) {
            $hp = $b.HostPort; $hip = $b.HostIp
            if ($hip -and $hip.Contains(':')) { $hip = "[$hip]" }
            $spec = if ($hip -and $hp) { "${hip}:${hp}:$($p.Name)" } elseif ($hp) { "${hp}:$($p.Name)" } else { $p.Name }
            $a.Add('-p'); $a.Add($spec)
        }
    }
    # volumes / bind mounts (named and anonymous volumes are re-attached by name, so data is kept)
    foreach ($m in @($c.Mounts)) {
        $src = if ($m.Type -eq 'bind') { $m.Source } elseif ($m.Type -eq 'volume') { $m.Name } else { $null }
        if ($src) { $spec = "${src}:$($m.Destination)"; if (-not $m.RW) { $spec += ':ro' }; $a.Add('-v'); $a.Add($spec) }
    }
    foreach ($t in Get-Props $hc.Tmpfs) { $a.Add('--tmpfs'); $a.Add($(if ($t.Value) { "$($t.Name):$($t.Value)" } else { $t.Name })) }
    # networks
    $nm = $hc.NetworkMode
    $isDefault = (-not $nm) -or ($nm -eq 'default') -or ($nm -eq 'bridge')
    $primary = if ($isDefault) { 'bridge' } else { $nm }
    if (-not $isDefault) { $a.Add('--network'); $a.Add($nm) }
    foreach ($n in Get-Props $c.NetworkSettings.Networks) {
        $v = $n.Value; $al = @($v.Aliases | Where-Object { $_ -and $_ -ne $short })
        $ip = $v.IPAMConfig.IPv4Address
        if ($n.Name -eq $primary) {
            if (-not $isDefault) { foreach ($x in $al) { $a.Add('--network-alias'); $a.Add($x) } }
            if ($ip) { $a.Add('--ip'); $a.Add($ip) }
        } elseif ($nm -ne 'host' -and $nm -ne 'none') {
            $line = "docker network connect"
            foreach ($x in $al) { $line += " --alias $(ConvertTo-ShQuote $x)" }
            if ($ip) { $line += " --ip $(ConvertTo-ShQuote $ip)" }
            $after.Add("$line $(ConvertTo-ShQuote $n.Name) `"`$N`" || fail `"could not join network`"")
        }
    }
    # host settings
    $rp = $hc.RestartPolicy
    if ($rp.Name -and $rp.Name -ne 'no') { $r = $rp.Name; if ($rp.Name -eq 'on-failure' -and $rp.MaximumRetryCount) { $r += ":$($rp.MaximumRetryCount)" }; $a.Add('--restart'); $a.Add($r) }
    if ($hc.Privileged)     { $a.Add('--privileged') }
    if ($hc.Init)           { $a.Add('--init') }
    if ($hc.ReadonlyRootfs) { $a.Add('--read-only') }
    foreach ($x in @($hc.CapAdd))      { if ($x) { $a.Add('--cap-add');      $a.Add($x) } }
    foreach ($x in @($hc.CapDrop))     { if ($x) { $a.Add('--cap-drop');     $a.Add($x) } }
    foreach ($x in @($hc.ExtraHosts))  { if ($x) { $a.Add('--add-host');     $a.Add($x) } }
    foreach ($x in @($hc.Dns))         { if ($x) { $a.Add('--dns');          $a.Add($x) } }
    foreach ($x in @($hc.SecurityOpt)) { if ($x) { $a.Add('--security-opt'); $a.Add($x) } }
    foreach ($x in @($hc.GroupAdd))    { if ($x) { $a.Add('--group-add');    $a.Add($x) } }
    foreach ($d in @($hc.Devices))     { if ($d) { $a.Add('--device'); $a.Add("$($d.PathOnHost):$($d.PathInContainer):$($d.CgroupPermissions)") } }
    foreach ($s in Get-Props $hc.Sysctls) { $a.Add('--sysctl'); $a.Add("$($s.Name)=$($s.Value)") }
    if ($hc.Memory -gt 0)   { $a.Add('--memory'); $a.Add("$($hc.Memory)") }
    if ($hc.NanoCpus -gt 0) { $a.Add('--cpus');   $a.Add(([double]$hc.NanoCpus / 1e9).ToString([cultureinfo]::InvariantCulture)) }
    if ($hc.ShmSize -and $hc.ShmSize -ne 67108864) { $a.Add('--shm-size'); $a.Add("$($hc.ShmSize)") }
    if ($hc.LogConfig.Type -and ($hc.LogConfig.Type -ne 'json-file' -or (Get-Props $hc.LogConfig.Config).Count)) {
        $a.Add('--log-driver'); $a.Add($hc.LogConfig.Type)
        foreach ($o in Get-Props $hc.LogConfig.Config) { $a.Add('--log-opt'); $a.Add("$($o.Name)=$($o.Value)") }
    }
    # container settings that differ from the image defaults
    if ($cfg.User -and $cfg.User -ne $icfg.User)                 { $a.Add('--user'); $a.Add($cfg.User) }
    if ($cfg.WorkingDir -and $cfg.WorkingDir -ne $icfg.WorkingDir) { $a.Add('-w');     $a.Add($cfg.WorkingDir) }
    if ($cfg.Hostname -and $cfg.Hostname -ne $short -and $nm -ne 'host') { $a.Add('--hostname'); $a.Add($cfg.Hostname) }
    if ($cfg.StopSignal -and $cfg.StopSignal -ne $icfg.StopSignal) { $a.Add('--stop-signal'); $a.Add($cfg.StopSignal) }
    if ($cfg.StopTimeout)   { $a.Add('--stop-timeout'); $a.Add("$($cfg.StopTimeout)") }
    if ($cfg.Tty)           { $a.Add('-t') }
    if ($cfg.OpenStdin)     { $a.Add('-i') }
    if ((ConvertTo-JsonKey $cfg.Healthcheck) -ne (ConvertTo-JsonKey $icfg.Healthcheck)) {
        $t = @($cfg.Healthcheck.Test)
        if ($t[0] -eq 'NONE') { $a.Add('--no-healthcheck') }
        elseif ($t.Count -gt 1) {
            $a.Add('--health-cmd'); $a.Add(($t[1..($t.Count - 1)] -join ' '))
            foreach ($pair in @(@('Interval','--health-interval'), @('Timeout','--health-timeout'), @('StartPeriod','--health-start-period'))) {
                $ns = $cfg.Healthcheck.($pair[0]); if ($ns) { $a.Add($pair[1]); $a.Add("$([math]::Round($ns / 1e6))ms") }
            }
            if ($cfg.Healthcheck.Retries) { $a.Add('--health-retries'); $a.Add("$($cfg.Healthcheck.Retries)") }
        }
    }
    $trail = New-Object System.Collections.Generic.List[string]
    $entDiff = (ConvertTo-JsonKey $cfg.Entrypoint) -ne (ConvertTo-JsonKey $icfg.Entrypoint)
    $cmdDiff = (ConvertTo-JsonKey $cfg.Cmd) -ne (ConvertTo-JsonKey $icfg.Cmd)
    $ent = @($cfg.Entrypoint | Where-Object { $_ })
    if ($entDiff) {
        $a.Add('--entrypoint'); $a.Add($(if ($ent.Count) { $ent[0] } else { '' }))
        if ($ent.Count -gt 1) { foreach ($x in $ent[1..($ent.Count - 1)]) { $trail.Add($x) } }
        foreach ($x in @($cfg.Cmd)) { if ($null -ne $x) { $trail.Add($x) } }
    } elseif ($cmdDiff) { foreach ($x in @($cfg.Cmd)) { if ($null -ne $x) { $trail.Add($x) } } }

    $wasRunning = if ($c.State.Running) { 1 } else { 0 }
    $createLine = "docker create --name `"`$N`" " + (($a | ForEach-Object { ConvertTo-ShQuote $_ }) -join ' ') + " $(ConvertTo-ShQuote $cfg.Image)" +
                  $(if ($trail.Count) { ' ' + (($trail | ForEach-Object { ConvertTo-ShQuote $_ }) -join ' ') } else { '' })
    # make sure the name the container was created from now points at the image we just loaded
    $tagLine = if ($cfg.Image -ne "${ImageName}:latest" -and $cfg.Image -ne $ImageName) { "docker tag $(ConvertTo-ShQuote "${ImageName}:latest") $(ConvertTo-ShQuote $cfg.Image)" } else { ':' }

    $sh = @'
N=@@NAME@@
OLD="${N}_old"
WAS=@@WAS@@
MAX=@@MAX@@
docker inspect "$N" >/dev/null 2>&1 || { echo "container $N not found"; exit 1; }
docker rm -f "$OLD" >/dev/null 2>&1
@@TAG@@
docker rename "$N" "$OLD" || exit 1
docker stop "$OLD" >/dev/null 2>&1
fail() {
  echo "FAILED: $1 - putting the old container back"
  docker rm -f "$N" >/dev/null 2>&1
  docker rename "$OLD" "$N"
  [ "$WAS" = 1 ] && docker start "$N" >/dev/null
  exit 1
}
@@CREATE@@ >/dev/null || fail "could not create the new container"
@@AFTER@@
if [ "$WAS" = 1 ]; then
  docker start "$N" >/dev/null || fail "could not start the new container"
  i=0
  while [ "$i" -lt "$MAX" ]; do
    st=$(docker inspect -f '{{.State.Status}}' "$N")
    hl=$(docker inspect -f '{{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}' "$N")
    [ "$st" = running ] || fail "container is $st"
    [ "$hl" = unhealthy ] && fail "container is unhealthy"
    if [ "$i" -ge 3 ] && { [ "$hl" = healthy ] || [ "$hl" = none ]; }; then break; fi
    i=$((i+1)); sleep 1
  done
  [ "$i" -lt "$MAX" ] || fail "timed out waiting for the container to become healthy"
fi
docker rm "$OLD" >/dev/null
#docker image prune -f >/dev/null
echo "Container $N is now running the new image."
'@
    $sh = $sh.Replace('@@NAME@@', (ConvertTo-ShQuote $ContainerName)).Replace('@@WAS@@', "$wasRunning").Replace('@@MAX@@', "$HealthWaitSec").
             Replace('@@TAG@@', $tagLine).Replace('@@CREATE@@', $createLine).Replace('@@AFTER@@', ($after -join "`n"))
    $sh = $sh.Replace("`r`n", "`n")
    if (-not $a.Count) { Write-Host "Warning: nothing to copy over - is '$ContainerName' the right container?" -ForegroundColor Yellow }

    Write-Host "Recreating '$ContainerName' on the new image (waits for it to be healthy, rolls back if not) ..." -ForegroundColor Cyan
    $b64 = [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($sh))
    Invoke-Ssh "echo $b64 | base64 -d | sh" | ForEach-Object { Write-Host "  $_" }
    Write-Host "Redeploy complete." -ForegroundColor Green
}

# ======================================================================================
#  WHAT TO DO THIS RUN (asked up front, so you can walk away afterwards)
# ======================================================================================
function Read-YesNo([string]$Question, [bool]$Default) {
    $hint = if ($Default) { 'Y/n' } else { 'y/N' }
    $r = "$(Read-Host "$Question ($hint)")".Trim()
    if (-not $r) { return $Default }
    return ($r -match '^(y|yes)$')
}
function Wait-AndExit([int]$Code, [int]$Seconds) {
    for ($i = $Seconds; $i -gt 0; $i--) { Write-Host "`rTime remaining: $i seconds " -NoNewline; Start-Sleep -Seconds 1 }
    exit $Code
}

$TarPath   = Join-Path $OutputDir "$ImageName.tar"
$TarExists = Test-Path -LiteralPath $TarPath

# --- AUTO-DETECT THE UPLOAD SERVER (before asking anything): local first, then remote/VPN, else build-only ---
Write-Host "Looking for the Docker host ..." -ForegroundColor Cyan
$ServerAvailable = $false
foreach ($cand in @(@{ Mode = 'local';  Addr = $LocalHost },
                    @{ Mode = 'remote'; Addr = $RemoteHost })) {
    Write-Host "  Trying $($cand.Mode) address $($cand.Addr) ... " -NoNewline
    if (Test-HostUp $cand.Addr) {
        Write-Host "reachable" -ForegroundColor Green
        $DeployHost = $cand.Addr; $DeployMode = $cand.Mode; $ServerAvailable = $true
        break
    }
    Write-Host "no response" -ForegroundColor Yellow
}
if ($ServerAvailable) {
    if ($DeployMode -eq 'local') { Write-Host "Upload target: LOCAL server ($DeployHost)" -ForegroundColor Green }
    else                         { Write-Host "Upload target: REMOTE server over VPN ($DeployHost)" -ForegroundColor Green }
} else {
    Write-Host "`nNo server reachable (tried local $LocalHost and remote $RemoteHost)." -ForegroundColor Yellow
    Write-Host "*** BUILD ONLY MODE - uploading and redeploying are not available this run ***" -ForegroundColor Yellow
}

Write-Host "`nWhat do you want to do?  (Enter = the default shown)" -ForegroundColor Cyan
$DoBuild  = Read-YesNo "  1. Build the image and save it to $TarPath" $false
$DoLoad   = $false
$DoDeploy = $false
if ($ServerAvailable) {
    $DoLoad   = Read-YesNo "  2. Load the image to Docker '${DeployUser}@${DeployHost}' ($DeployMode server)" $false
    $DoDeploy = Read-YesNo "  3. Redeploy container '$ContainerName' with the new image" $false
}

# Step 4 needs git and a version.go to read the version from; otherwise it is simply not offered
$DoGit = $false
$AppVersion = Get-AppVersion
if (Test-GitRepo) {
    if ($AppVersion) {
        $CommitMessage = "$GitCommitPrefix$AppVersion"
        $DoGit = Read-YesNo "  4. Commit and push to git as '$CommitMessage' (committed before the build so it is stamped clean; pushed last, only if everything above worked)" $false
    } else { Write-Host "  (Step 4, git, is not offered: could not read the version from $ImageName\version.go)" -ForegroundColor Gray }
} else { Write-Host "  (Step 4, git, is not offered: git is not installed or this is not a git repository)" -ForegroundColor Gray }

if (-not ($DoBuild -or $DoLoad -or $DoDeploy -or $DoGit)) { Write-Host "`nNothing selected - nothing to do." -ForegroundColor Yellow; Wait-AndExit 0 3 }
if ($DoLoad -and -not $DoBuild) {
    if ($TarExists) { Write-Host "(Step 2 will send the existing file, saved $((Get-Item -LiteralPath $TarPath).LastWriteTime))" -ForegroundColor Yellow }
    else            { Write-Host "(No saved image file yet - the local '$ImageName' image will be saved first)" -ForegroundColor Yellow }
}
if ($DoDeploy -and -not $DoLoad) { Write-Host "(Step 3 will use whichever '$ImageName' image is already loaded on the server)" -ForegroundColor Yellow }

# If anything is going to the server, log in NOW (right after the questions) so nothing waits for you later
$SshReady = $false
if ($DoLoad -or $DoDeploy) {
    try { Start-SshSession; Test-SshLogin; $SshReady = $true }
    catch {
        Stop-SshSession
        Write-Host "`nDEPLOY ERROR: $_" -ForegroundColor Red
        $ExitCode = 1
        $DoLoad = $false; $DoDeploy = $false
        if (-not $DoBuild) { Wait-AndExit 1 60 }
        Write-Host "Carrying on with the build only." -ForegroundColor Yellow
    }
}

# Docker Desktop is only needed to build, or to save an image that has no file yet
$NeedDocker = $DoBuild -or ($DoLoad -and -not $TarExists)

function Save-ImageFile {
    New-Item -ItemType Directory -Force -Path $OutputDir | Out-Null
    # Keep the previous tar(s) as NAME_YYYY-MM-DD.tar.bak. Only done after a
    # successful build, so a failed build never costs you your last good image.
    $Today = Get-Date -Format "yyyy-MM-dd"
    Get-ChildItem -LiteralPath $OutputDir -File |
        Where-Object { $_.Extension -eq ".tar" } |
        ForEach-Object {
            $Base    = $_.BaseName
            $NewName = "${Base}_${Today}.tar.bak"
            $Counter = 2
            # Several builds on one day: ..._2026-10-03_2.tar.bak, _3, ...
            while (Test-Path -LiteralPath (Join-Path $OutputDir $NewName)) {
                $NewName = "${Base}_${Today}_${Counter}.tar.bak"
                $Counter++
            }
            Write-Host "Renaming $($_.Name) -> $NewName" -ForegroundColor Yellow
            Rename-Item -LiteralPath $_.FullName -NewName $NewName
        }
    Write-Host "`nSaving image to $TarPath..." -ForegroundColor Cyan
    docker save -o $TarPath "${ImageName}:latest"
    if ($LASTEXITCODE -ne 0) { throw "docker save failed (exit code $LASTEXITCODE)" }
}

# 1. CHECK / START DOCKER (only if needed)
if ($NeedDocker) {
    Write-Host "`nChecking Docker status..." -ForegroundColor Cyan
    if (Test-DockerEngine) {
        Write-Host "Docker is already running." -ForegroundColor Green
    } else {
        Write-Host "Docker is not running. Starting Docker Desktop..." -ForegroundColor Yellow
        docker desktop start
        $WasStartedByScript = $true

        $RetryCount = 0
        while (-not (Test-DockerEngine)) {
            $RetryCount++
            if ($RetryCount -ge $MaxRetries) {
                Write-Error "Docker failed to start within the time limit. Exiting."
                exit 1
            }
            Write-Host "Waiting for Docker Engine ($RetryCount/$MaxRetries)..." -ForegroundColor Gray
            Start-Sleep -Seconds $SleepSeconds
        }
        Write-Host "Docker Engine is ready!" -ForegroundColor Green
    }
}

# 2. RUN THE CHOSEN STEPS (finally block guarantees Docker gets stopped if this script started it)
try {
    # --- step 1: build + save ---
    if ($DoBuild) {
        Write-Host "`nEntering '$ImageName' directory..." -ForegroundColor Cyan
        Push-Location "$ImageName"
        try {
            # Step 4 ticked: commit BEFORE building (local only, nothing is pushed yet) so the build is stamped with the real,
            # clean commit instead of "<previous commit>-dirty". The push still waits until everything has worked.
            if ($DoGit) { Invoke-GitCommit $CommitMessage }
            $Commit    = Get-GitCommit
            $BuildTime = (Get-Date).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")
            Write-Host "`nBuilding image '$ImageName'..." -ForegroundColor Cyan
            docker build --no-cache -t $ImageName --build-arg "GIT_COMMIT=$Commit" --build-arg "BUILD_TIME=$BuildTime" .
            #docker build --no-cache -t $ImageName --build-arg "BUILD_TIME=$BuildTime" .
            if ($LASTEXITCODE -ne 0) { throw "docker build failed (exit code $LASTEXITCODE)" }
        }
        finally { Pop-Location }
        Save-ImageFile
        Write-Host "Build complete." -ForegroundColor Green
    }
    elseif ($DoLoad -and -not $TarExists) {
        Save-ImageFile
    }

    # --- steps 2 + 3: send / redeploy (already logged in at the start) ---
    if ($SshReady -and ($DoLoad -or $DoDeploy)) {
        try {
            if ($DoLoad)   { Send-ImageToHost }
            if ($DoDeploy) { Invoke-Redeploy }
        }
        catch {
            Write-Host "`nDEPLOY ERROR: $_" -ForegroundColor Red
            $ExitCode = 1
        }
    }

    # --- step 4: commit + push, LAST and only if everything chosen above worked. A failed build, a failed upload, or a
    #     container that was rolled back to the old one all leave git untouched. The container has already passed its
    #     health check by this point (Invoke-Redeploy waits for it). ---
    if ($DoGit) {
        if ($ExitCode -eq 0) {
            # Whatever the build left behind (the saved image) goes in a second commit so the stamped commit stays exact.
            if ($DoBuild) { Invoke-GitCommit "$CommitMessage (docker image)" } else { Invoke-GitCommit $CommitMessage }
            Invoke-GitPush
        }
        else { Write-Host "`nNot committing or pushing to git because a step above failed." -ForegroundColor Yellow }
    }
}
catch {
    Write-Host "ERROR: $_" -ForegroundColor Red
    $ExitCode = 1
}
finally {
    Stop-SshSession   # forget the password
    # 3. STOP DOCKER (only if this script started it)
    if ($WasStartedByScript) {
        Write-Host "`nStopping Docker Desktop..." -ForegroundColor Yellow
        docker desktop stop
        Write-Host "Docker Desktop stopped." -ForegroundColor Green
    } else {
        Write-Host "`nLeaving Docker Desktop running (it was already running or not needed)." -ForegroundColor Gray
    }
}

# Countdown, longer when something went wrong so you can read the error
Wait-AndExit $ExitCode $(if ($ExitCode -eq 1) { 60 } else { 5 })