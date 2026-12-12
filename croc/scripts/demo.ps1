#Requires -Version 5.1
# Runs on Windows PowerShell 5.1 and PowerShell 7. Keep this file UTF-8 with BOM.
param(
    [Parameter(Mandatory)][string] $Binary,
    [string] $Benchmark,
    [string] $Python = 'python',
    [switch] $Automatic
)

$ErrorActionPreference = 'Stop'
$exe = (Resolve-Path -LiteralPath $Binary).Path
$folder = New-Item -ItemType Directory -Path (Join-Path ([IO.Path]::GetTempPath()) ('croc-agile-demo-' + [Guid]::NewGuid().ToString('N').Substring(0, 8)))
$processes = [Collections.Generic.List[Diagnostics.Process]]::new()
$previous = @{}
$envNames = @('CROC_SECRET','CROC_CONFIG_DIR','SOCKS5_PROXY','HTTP_PROXY','HTTPS_PROXY','ALL_PROXY','UMAMI_URL','UMAMI_WEBSITE_ID','SITE_URL')
foreach ($name in $envNames) {
    $previous[$name] = [Environment]::GetEnvironmentVariable($name)
}

function New-RandomBytes([int] $Count) {
    $bytes = [byte[]]::new($Count)
    $rng = [Security.Cryptography.RandomNumberGenerator]::Create()
    try { $rng.GetBytes($bytes) } finally { $rng.Dispose() }
    return ,$bytes
}

function New-Code {
    return [BitConverter]::ToString((New-RandomBytes 2)).Replace('-', '') + '-' +
        [BitConverter]::ToString((New-RandomBytes 12)).Replace('-', '')
}

function Pause-Demo([string] $Message) {
    Write-Host $Message
    if (-not $Automatic) {
        [void](Read-Host 'Enter để tiếp tục')
    }
}

function Start-Croc([string] $Name, [string[]] $Command, [string] $WorkingDirectory) {
    $params = @{
        FilePath = $exe
        ArgumentList = ($Command | ForEach-Object { if ($_ -match '\s|^$') { '"' + $_ + '"' } else { $_ } })
        WorkingDirectory = $WorkingDirectory
        WindowStyle = 'Hidden'
        RedirectStandardOutput = Join-Path $folder.FullName "$Name.stdout.log"
        RedirectStandardError = Join-Path $folder.FullName "$Name.stderr.log"
        PassThru = $true
    }
    $child = Start-Process @params
    # Windows PowerShell 5.1 reports ExitCode only if the handle is opened before exit.
    $null = $child.Handle
    $processes.Add($child)
    return $child
}

function Wait-Listen([string] $HostName, [int] $Port, [Diagnostics.Process] $Owner) {
    $deadline = [DateTime]::UtcNow.AddSeconds(10)
    while ([DateTime]::UtcNow -lt $deadline) {
        if ($Owner.HasExited) { throw "Process for ${HostName}:$Port exited early. See logs in $($folder.FullName)" }
        $client = [Net.Sockets.TcpClient]::new()
        try { $client.Connect($HostName, $Port); return } catch { Start-Sleep -Milliseconds 100 } finally { $client.Dispose() }
    }
    throw "${HostName}:$Port is not ready"
}

# Every destination chunk must be the original bytes or still unwritten.
function Measure-Chunks([string] $Source, [string] $Target) {
    $result = [ordered]@{ Matching = 0; Empty = 0; Foreign = 0 }
    if (-not (Test-Path -LiteralPath $Target)) { return [pscustomobject]$result }
    $a = [IO.File]::OpenRead($Source)
    $b = [IO.File]::Open($Target, 'Open', 'Read', 'ReadWrite')
    try {
        $x = [byte[]]::new(32768); $y = [byte[]]::new(32768); $zero = [byte[]]::new(32768)
        while (($n = $a.Read($x, 0, $x.Length)) -gt 0) {
            [Array]::Clear($y, 0, $y.Length)
            [void]$b.Read($y, 0, $n)
            $sy = [Convert]::ToBase64String($y, 0, $n)
            if ([Convert]::ToBase64String($x, 0, $n) -ceq $sy) { $result.Matching++ }
            elseif ([Convert]::ToBase64String($zero, 0, $n) -ceq $sy) { $result.Empty++ }
            else { $result.Foreign++ }
        }
    } finally {
        $a.Dispose(); $b.Dispose()
    }
    return [pscustomobject]$result
}

function Stop-Croc([Diagnostics.Process] $Child) {
    if (-not $Child.HasExited) {
        $Child.Kill()
    }
    $Child.WaitForExit()
}

function Join-Transfer([Diagnostics.Process] $Sender, [Diagnostics.Process] $Receiver) {
    if (-not $Receiver.WaitForExit(40000) -or -not $Sender.WaitForExit(10000) -or
        $Sender.ExitCode -ne 0 -or $Receiver.ExitCode -ne 0) {
        throw "Transfer failed. See logs in $($folder.FullName)"
    }
}

function Start-Transfer([string] $Name, [int] $Interval, [switch] $Throttle, [switch] $DebugReceiver) {
    $env:CROC_SECRET = New-Code
    $limit = if ($Throttle) { @('--throttleUpload', '4M') } else { @() }
    $debug = if ($DebugReceiver) { @('--debug') } else { @() }
    $sender = Start-Croc "$Name-sender" ($common + $limit + @('--agile-chunks', "$Interval", 'send', '--no-local',
        '--transport', 'relay', '--no-multi', '--hash', 'highway', 'fixture.bin')) $folder.FullName
    $receiver = Start-Croc "$Name-receiver" ($common + $debug + @('--ip', $address, '--out', $out)) $out
    return $sender, $receiver
}

function Show-Result([string] $Name) {
    Get-Content -Raw -LiteralPath (Join-Path $folder.FullName "$Name-sender.stderr.log") |
        Select-String -Pattern '\[agile\][^\r\n]+' -AllMatches |
        ForEach-Object { $_.Matches.Value }
    $received = (Get-FileHash -Algorithm SHA256 -LiteralPath $target).Hash
    if ($received -ne $expected) {
        throw "SHA-256 mismatch. See logs in $($folder.FullName)"
    }
    Write-Host "SHA-256 khớp $received"
}

try {
    foreach ($name in $envNames) { [Environment]::SetEnvironmentVariable($name, $null) }
    $env:CROC_CONFIG_DIR = [IO.Directory]::CreateDirectory((Join-Path $folder.FullName 'config')).FullName
    $env:HTTP_PROXY = 'http://127.0.0.1:1'
    $env:HTTPS_PROXY = 'http://127.0.0.1:1'
    $out = [IO.Directory]::CreateDirectory((Join-Path $folder.FullName 'received')).FullName
    $source = Join-Path $folder.FullName 'fixture.bin'
    $target = Join-Path $out 'fixture.bin'
    [IO.File]::WriteAllBytes($source, (New-RandomBytes 20000000))
    $expected = (Get-FileHash -Algorithm SHA256 -LiteralPath $source).Hash
    $address = '127.0.0.1:19009'
    $agileCommon = @('--relay6', '', '--agile', 'both', '--yes', '--overwrite',
        '--no-update-check', '--ignore-stdin', '--disable-clipboard', '--no-compress')
    $common = @('--relay', $address) + $agileCommon
    $proxyScript = Join-Path $PSScriptRoot 'tamper_proxy.py'
    if (-not (Get-Command $Python -ErrorAction SilentlyContinue) -or -not (Test-Path -LiteralPath $proxyScript)) {
        throw "Python ('$Python') and scripts\tamper_proxy.py are required for the malicious relay step"
    }
    $relay = Start-Croc 'relay' @('relay', '--host', '127.0.0.1', '--ports', '19009,19010') $folder.FullName
    $deadline = [DateTime]::UtcNow.AddSeconds(8)
    do {
        if ($relay.HasExited) { throw 'Loopback relay failed to start' }
        $listening = @(netstat.exe -ano -p tcp | Where-Object { $_ -match "LISTENING\s+$($relay.Id)\s*$" })
        if ($listening.Count -eq 2) { break }
        Start-Sleep -Milliseconds 100
    } while ([DateTime]::UtcNow -lt $deadline)
    if ($listening.Count -ne 2 -or @($listening | Where-Object { $_ -notmatch '127\.0\.0\.1:190(09|10)\s' }).Count) {
        throw 'Expected two IPv4 loopback listeners for the relay'
    }
    Pause-Demo 'Relay loopback đã sẵn sàng. Bắt đầu demo AES-GCM → ChaCha20-Poly1305.'
    $sender, $receiver = Start-Transfer 'rotate' 100
    Join-Transfer $sender $receiver
    Show-Result 'rotate'
    Remove-Item -LiteralPath $target

    Pause-Demo 'Relay độc hại: proxy đứng giữa sender và relay, lật 1 bit trong chunk seq=1 của epoch 2.'
    $mitmRelay = Start-Croc 'mitm-relay' @('relay', '--host', '127.0.0.2', '--ports', '19019,19020') $folder.FullName
    Wait-Listen '127.0.0.2' 19019 $mitmRelay
    $proxyArgs = @('-I', $proxyScript, '--listen', '127.0.0.1', '--target', '127.0.0.2', '--ports', '19019,19020',
        '--rule', 'action=flip,channel=data,direction=c2s,epoch=2,seq=1')
    $proxy = Start-Process -FilePath $Python -PassThru -WindowStyle Hidden -WorkingDirectory $folder.FullName `
        -ArgumentList ($proxyArgs | ForEach-Object { if ($_ -match '\s') { '"' + $_ + '"' } else { $_ } }) `
        -RedirectStandardOutput (Join-Path $folder.FullName 'mitm-proxy.log') `
        -RedirectStandardError (Join-Path $folder.FullName 'mitm-proxy.err.log')
    $null = $proxy.Handle
    $processes.Add($proxy)
    Wait-Listen '127.0.0.1' 19019 $proxy
    $tamperOut = [IO.Directory]::CreateDirectory((Join-Path $folder.FullName 'received-tamper')).FullName
    $env:CROC_SECRET = New-Code
    $sender = Start-Croc 'tamper-sender' (@('--relay', '127.0.0.1:19019') + $agileCommon + @('--agile-chunks', '4',
        'send', '--no-local', '--transport', 'relay', '--no-multi', '--hash', 'highway', 'fixture.bin')) $folder.FullName
    $receiver = Start-Croc 'tamper-receiver' (@('--relay', '127.0.0.2:19019', '--ip', '127.0.0.2:19019') +
        $agileCommon + @('--out', $tamperOut)) $tamperOut
    if (-not $receiver.WaitForExit(40000)) { throw "Receiver did not stop after tampering. See logs in $($folder.FullName)" }
    [void]$sender.WaitForExit(40000)
    Stop-Croc $proxy
    Get-Content -LiteralPath (Join-Path $folder.FullName 'mitm-proxy.log') |
        Select-String -Pattern '^\[relay-mitm\] (data header|FLIP)' | Select-Object -First 3 | ForEach-Object { $_.Line }
    Get-Content -Raw -LiteralPath (Join-Path $folder.FullName 'tamper-receiver.stderr.log') |
        Select-String -Pattern '\[agile\] rejected[^\r\n]+' -AllMatches | ForEach-Object { $_.Matches.Value }
    'stdout', 'stderr' | ForEach-Object { Join-Path $folder.FullName "tamper-sender.$_.log" } |
        Where-Object { Test-Path -LiteralPath $_ } | ForEach-Object { Get-Content -Raw -LiteralPath $_ } |
        Select-String -Pattern 'peer error: agile[^\r\n]+' -AllMatches | Select-Object -First 1 |
        ForEach-Object { "Sender: $($_.Matches[0].Value)" }
    if ($receiver.ExitCode -eq 0) { throw 'Receiver accepted a tampered transfer' }
    $chunks = Measure-Chunks $source (Join-Path $tamperOut 'fixture.bin')
    if ($chunks.Foreign -ne 0) { throw "Tampered bytes reached the destination file. See logs in $($folder.FullName)" }
    Write-Host "Receiver từ chối (exit $($receiver.ExitCode)). Tệp đích: $($chunks.Matching) chunk khớp nguồn, $($chunks.Empty) chunk chưa ghi, $($chunks.Foreign) chunk bị giả mạo."
    Stop-Croc $mitmRelay
    Remove-Item -LiteralPath $tamperOut -Recurse -Force

    Pause-Demo 'Dừng sender giữa chừng, sau đó thử lại trên tệp nhận dở.'
    $sender, $receiver = Start-Transfer 'partial' 100 -Throttle
    $deadline = [DateTime]::UtcNow.AddSeconds(20)
    do {
        $written = $false
        if (Test-Path -LiteralPath $target) {
            $inputFile = [IO.File]::Open($target, 'Open', 'Read', 'ReadWrite')
            try {
                [void]$inputFile.Seek(8000000, 'Begin')
                $buffer = [byte[]]::new(4096)
                [void]$inputFile.Read($buffer, 0, $buffer.Length)
                $written = [Convert]::ToBase64String($buffer) -cne [Convert]::ToBase64String([byte[]]::new($buffer.Length))
            } finally {
                $inputFile.Dispose()
            }
        }
        if (-not $written) { Start-Sleep -Milliseconds 50 }
    } while (-not $written -and -not $sender.HasExited -and [DateTime]::UtcNow -lt $deadline)
    if (-not $written -or $sender.HasExited) { throw 'Did not reach the expected interruption point' }
    Stop-Croc $sender
    Stop-Croc $receiver
    if ((Get-FileHash -Algorithm SHA256 -LiteralPath $target).Hash -eq $expected) {
        throw 'Transfer already completed before interruption'
    }
    $sender, $receiver = Start-Transfer 'resume' 100 -DebugReceiver
    Join-Transfer $sender $receiver
    $requests = Select-String -LiteralPath (Join-Path $folder.FullName 'resume-receiver.stdout.log') -Pattern 'sending recipient ready with (\d+) chunks'
    $count = if ($requests) { [int]$requests[0].Matches[0].Groups[1].Value } else { 0 }
    $total = [int][Math]::Ceiling(20000000 / 32768)
    if ($count -lt 1 -or $count -ge $total) { throw 'Receiver did not reuse the partial file' }
    Write-Host "Yêu cầu lại $count/$total chunk"
    Show-Result 'resume'

    if ($Benchmark) {
        Pause-Demo 'Thông lượng trung vị, đơn vị MB/s'
        Import-Csv -LiteralPath $Benchmark | Where-Object { $_.reconnects -eq '0' -and $_.agile_timeouts -eq '0' } |
            Group-Object MB, mode | ForEach-Object {
                $speed = @($_.Group.MB_per_s | ForEach-Object { [double]$_ } | Sort-Object)
                $idx = [int][Math]::Floor($speed.Count / 2)
                $median = if ($speed.Count % 2) { $speed[$idx] } else { ($speed[$idx - 1] + $speed[$idx]) / 2 }
                [pscustomobject]@{ Case = $_.Name; Runs = $speed.Count; Median = $median }
            } | Format-Table
    }
    Write-Host "Bằng chứng demo tại $($folder.FullName)"
} finally {
    foreach ($child in $processes) { Stop-Croc $child }
    foreach ($path in @($source, $target)) {
        if ($path -and (Test-Path -LiteralPath $path -PathType Leaf)) {
            Remove-Item -LiteralPath $path
        }
    }
    foreach ($name in $envNames) { [Environment]::SetEnvironmentVariable($name, $previous[$name]) }
}
