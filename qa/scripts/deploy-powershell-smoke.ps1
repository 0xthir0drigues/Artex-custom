#Requires -Version 5.1

[CmdletBinding()]
param(
    [string]$RepoDir = "/repo"
)

Set-StrictMode -Version 2.0
$ErrorActionPreference = "Stop"

$WorkDir = Join-Path ([IO.Path]::GetTempPath()) ("artex-deploy-ps-" + [Guid]::NewGuid().ToString("N"))
$FakeBin = Join-Path $WorkDir "fake-bin"
$NoDocker = Join-Path $WorkDir "no-docker"
$Pwsh = Join-Path $PSHOME "pwsh"

New-Item -ItemType Directory -Path $FakeBin, $NoDocker -Force | Out-Null
Copy-Item -LiteralPath (Join-Path $RepoDir "deploy.ps1") -Destination (Join-Path $WorkDir "deploy.ps1")
Copy-Item -LiteralPath (Join-Path $RepoDir ".env.example") -Destination (Join-Path $WorkDir ".env.example")
Copy-Item -LiteralPath (Join-Path $RepoDir "qa/fixtures/fake-docker.sh") -Destination (Join-Path $FakeBin "docker")
& chmod 0755 (Join-Path $FakeBin "docker")

function Invoke-Deploy {
    param(
        [string]$PathValue,
        [string]$DockerMode,
        [Parameter(ValueFromRemainingArguments = $true)]
        [string[]]$DeployArguments
    )
    $oldPath = $env:PATH
    $oldMode = $env:FAKE_DOCKER_MODE
    $oldLog = $env:FAKE_DOCKER_LOG
    try {
        $env:PATH = $PathValue
        $env:FAKE_DOCKER_MODE = $DockerMode
        $env:FAKE_DOCKER_LOG = Join-Path $WorkDir "docker.log"
        $output = & $Pwsh -NoLogo -NoProfile -File (Join-Path $WorkDir "deploy.ps1") @DeployArguments 2>&1 | Out-String
        return [pscustomobject]@{ Status = $LASTEXITCODE; Output = $output }
    }
    finally {
        $env:PATH = $oldPath
        $env:FAKE_DOCKER_MODE = $oldMode
        $env:FAKE_DOCKER_LOG = $oldLog
    }
}

function Assert-Failure([int]$ExpectedStatus, [string]$ExpectedText, [object]$Result) {
    if ($Result.Status -ne $ExpectedStatus) {
        throw "Expected status $ExpectedStatus, got $($Result.Status).`n$($Result.Output)"
    }
    if (-not $Result.Output.Contains($ExpectedText)) {
        throw "Expected output containing '$ExpectedText'.`n$($Result.Output)"
    }
}

try {
    Assert-Failure 127 "Docker was not found" (Invoke-Deploy -PathValue $NoDocker -DockerMode "missing" -DeployArguments @("production", "status"))

    $testPath = $FakeBin + [IO.Path]::PathSeparator + $env:PATH
    Assert-Failure 127 "Docker Compose v2 is unavailable" (Invoke-Deploy -PathValue $testPath -DockerMode "no-compose" -DeployArguments @("production", "status"))
    Assert-Failure 1 "daemon is unavailable" (Invoke-Deploy -PathValue $testPath -DockerMode "no-daemon" -DeployArguments @("production", "status"))

    $result = Invoke-Deploy -PathValue $testPath -DockerMode "ok" -DeployArguments @("demo", "status")
    if ($result.Status -ne 0 -or -not $result.Output.Contains("Service status - artex-demo")) {
        throw "Successful dependency check did not reach the selected action.`n$($result.Output)"
    }

    $productionEnv = @(
        "POSTGRES_PASSWORD=postgres-test",
        "LITELLM_POSTGRES_PASSWORD=litellm-test",
        "LITELLM_MASTER_KEY=sk-master-test",
        "LITELLM_SALT_KEY=sk-salt-test",
        "LLM_SHIELD_API_KEY=sk-shield-test",
        "LLM_SHIELD_ENCRYPTION_KEY=sk-encryption-test",
        "LITELLM_DEEPSEEK_MODEL=deepseek/deepseek-flash",
        "LITELLM_DEEPSEEK_API_KEY=sk-deepseek-test",
        "LITELLM_CHATGPT_MODEL=",
        "LITELLM_LOCAL_MODEL=",
        "LITELLM_LOCAL_API_BASE="
    )
    [IO.File]::WriteAllLines((Join-Path $WorkDir ".env"), $productionEnv, (New-Object Text.UTF8Encoding -ArgumentList $false))
    $result = Invoke-Deploy -PathValue $testPath -DockerMode "ok" -DeployArguments @("production", "up")
    if ($result.Status -ne 0 -or -not $result.Output.Contains("Deploying artex")) {
        throw "Production deployment did not reach the Compose action.`n$($result.Output)"
    }

    $env:ARTEX_CONFIRM_DELETE = "yes"
    try {
        $result = Invoke-Deploy -PathValue $testPath -DockerMode "ok" -DeployArguments @("production", "delete")
    }
    finally {
        Remove-Item Env:ARTEX_CONFIRM_DELETE -ErrorAction SilentlyContinue
    }
    if ($result.Status -ne 0 -or -not $result.Output.Contains("Deleted only resources owned by Compose project 'artex'")) {
        throw "Confirmed project-scoped deletion did not reach Compose.`n$($result.Output)"
    }

    $dockerLog = [IO.File]::ReadAllText((Join-Path $WorkDir "docker.log"))
    if (-not $dockerLog.Contains("--project-name artex-demo") -or
        -not $dockerLog.Contains("up -d --build --wait") -or
        -not $dockerLog.Contains("down --volumes --remove-orphans")) {
        throw "Compose invocation did not preserve the selected project/action.`n$dockerLog"
    }

    Write-Output "PowerShell deploy dependency checks passed"
}
finally {
    Remove-Item -LiteralPath $WorkDir -Recurse -Force -ErrorAction SilentlyContinue
}
