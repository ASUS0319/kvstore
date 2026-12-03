# 崩溃恢复测试（Windows PowerShell）
#
# 原理：write 每落盘一条就打印 "OK i"。
# 随机时刻用 TerminateProcess（等价于 kill -9）杀掉进程，
# 重启后校验所有"被确认过"的 key 仍然存在。
#
# 用法：
#   .\crash_test.ps1                 # 默认 10 轮，每轮最多 20000 条
#   .\crash_test.ps1 -Iterations 30 -MaxWaitMs 1200

param(
    [int]$Iterations = 10,
    [int]$Records    = 20000,
    [int]$MinWaitMs  = 150,
    [int]$MaxWaitMs  = 800
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $MyInvocation.MyCommand.Path
$bin  = Join-Path $root 'kv.exe'

Write-Host '== build =='
Push-Location $root
try {
    go build -o $bin ./cmd/kv
    if ($LASTEXITCODE -ne 0) { throw 'build failed' }
} finally {
    Pop-Location
}

$passed = 0

for ($it = 1; $it -le $Iterations; $it++) {
    $dir = Join-Path $env:TEMP ("kvcrash-" + [guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $dir | Out-Null
    $outFile = Join-Path $dir 'stdout.txt'
    $errFile = Join-Path $dir 'stderr.txt'

    $proc = Start-Process -FilePath $bin `
        -ArgumentList @('write', '-dir', $dir, '-n', $Records) `
        -RedirectStandardOutput $outFile `
        -RedirectStandardError  $errFile `
        -PassThru -NoNewWindow

    Start-Sleep -Milliseconds (Get-Random -Minimum $MinWaitMs -Maximum $MaxWaitMs)

    if (-not $proc.HasExited) {
        # TerminateProcess：不给进程任何清理机会，等价于 kill -9
        Stop-Process -Id $proc.Id -Force
        $proc.WaitForExit()
    }

    # 最后一条被确认的写
    $lastOk = 0
    if (Test-Path $outFile) {
        foreach ($line in Get-Content $outFile) {
            if ($line -match '^OK (\d+)$') { $lastOk = [int]$Matches[1] }
        }
    }

    if ($lastOk -eq 0) {
        Write-Host ("iteration {0}: no acked write before kill, skipped" -f $it) -ForegroundColor Yellow
        Remove-Item -Recurse -Force $dir
        continue
    }

    & $bin verify -dir $dir -upto $lastOk | Out-Null
    if ($LASTEXITCODE -ne 0) {
        Write-Host ("iteration {0}: FAILED (acked={1}, dir={2})" -f $it, $lastOk, $dir) -ForegroundColor Red
        throw "crash recovery failed"
    }

    $passed++
    Write-Host ("iteration {0}: ok  (acked {1} writes survived)" -f $it, $lastOk) -ForegroundColor Green
    Remove-Item -Recurse -Force $dir
}

Write-Host ("== {0}/{1} iterations passed ==" -f $passed, $Iterations) -ForegroundColor Cyan
