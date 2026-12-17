#Requires -Version 5.1

[Diagnostics.CodeAnalysis.SuppressMessageAttribute("PSAvoidUsingWriteHost", "", Justification = "Interactive deployment wizard output requires host colors and prompts.")]
[CmdletBinding()]
param(
    [Parameter(Position = 0)]
    [string]$Mode = "",

    [Parameter(Position = 1)]
    [string]$Action = ""
)

Set-StrictMode -Version 2.0
$ErrorActionPreference = "Stop"

$RootDir = Split-Path -Parent $MyInvocation.MyCommand.Path
Set-Location -LiteralPath $RootDir
$Utf8NoBom = New-Object System.Text.UTF8Encoding -ArgumentList $false
$script:Mode = $Mode
$script:Action = $Action

function Write-Banner {
    Write-Host ""
    Write-Host "+----------------------------------------------+" -ForegroundColor Cyan
    Write-Host "|  ARTEX - Secure deployment wizard            |" -ForegroundColor Cyan
    Write-Host "+----------------------------------------------+" -ForegroundColor Cyan
}

function Write-Section([string]$Text) {
    Write-Host ""
    Write-Host "-- $Text" -ForegroundColor White
}

function Write-Info([string]$Text) {
    Write-Host "[i] $Text" -ForegroundColor Cyan
}

function Write-Success([string]$Text) {
    Write-Host "[+] $Text" -ForegroundColor Green
}

function Write-ArtexWarning([string]$Text) {
    Write-Host "[!] $Text" -ForegroundColor Yellow
}

function Write-Failure([string]$Text) {
    [Console]::Error.WriteLine("[x] $Text")
}

function Test-DockerCommand {
    param(
        [Parameter(Mandatory = $true)]
        [string[]]$Arguments
    )

    # Windows PowerShell 5.1 promotes redirected native stderr records to
    # PowerShell errors. Docker writes ordinary progress messages to stderr,
    # so ErrorActionPreference=Stop would otherwise abort on lines such as
    # "Image ... Building" even when the native process is still healthy.
    $previousPreference = $ErrorActionPreference
    try {
        $ErrorActionPreference = "Continue"
        & docker @Arguments *> $null
        return $LASTEXITCODE -eq 0
    }
    finally {
        $ErrorActionPreference = $previousPreference
    }
}

function Test-InteractiveTerminal {
    try {
        return [Environment]::UserInteractive -and -not [Console]::IsInputRedirected
    }
    catch {
        return [Environment]::UserInteractive
    }
}

function Test-ContainerRuntime {
    if ($null -eq (Get-Command docker -ErrorAction SilentlyContinue)) {
        Write-Failure "Docker was not found. Install Docker Desktop or Docker Engine with the Compose v2 plugin, then try again."
        exit 127
    }

    if (-not (Test-DockerCommand -Arguments @("compose", "version"))) {
        Write-Failure "Docker Compose v2 is unavailable. Install the Compose plugin so 'docker compose version' succeeds."
        exit 127
    }

    if (-not (Test-DockerCommand -Arguments @("info"))) {
        Write-Failure "Docker is installed, but its daemon is unavailable or this user lacks permission. Start Docker and verify that 'docker info' succeeds."
        exit 1
    }

    $previousPreference = $ErrorActionPreference
    try {
        $ErrorActionPreference = "Continue"
        $serverOS = @(& docker info --format "{{.OSType}}" 2>$null) | Select-Object -First 1
        $serverOSExitCode = $LASTEXITCODE
    }
    finally {
        $ErrorActionPreference = $previousPreference
    }
    if ($serverOSExitCode -ne 0 -or [string]::IsNullOrWhiteSpace([string]$serverOS)) {
        Write-Failure "Docker is available, but its container mode could not be determined. Verify that 'docker info --format {{.OSType}}' succeeds."
        exit 1
    }
    if (([string]$serverOS).Trim() -ne "linux") {
        Write-Failure "Artex requires Linux containers. Switch Docker Desktop to Linux containers, then try again."
        exit 1
    }
}

function Get-RandomSecret {
    $bytes = New-Object byte[] 24
    $rng = [Security.Cryptography.RandomNumberGenerator]::Create()
    try {
        $rng.GetBytes($bytes)
    }
    finally {
        $rng.Dispose()
    }
    return ([BitConverter]::ToString($bytes) -replace "-", "").ToLowerInvariant()
}

function Get-EnvValue([string]$File, [string]$Key) {
    if (-not (Test-Path -LiteralPath $File -PathType Leaf)) {
        return ""
    }
    $value = ""
    $prefix = "$Key="
    foreach ($line in [IO.File]::ReadAllLines((Resolve-Path -LiteralPath $File))) {
        if ($line.StartsWith($prefix, [StringComparison]::Ordinal)) {
            $value = $line.Substring($prefix.Length)
        }
    }
    return $value
}

function Write-Utf8File([string]$File, [string[]]$Lines) {
    $absolutePath = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($File)
    [IO.File]::WriteAllLines($absolutePath, $Lines, $script:Utf8NoBom)
}

function Write-EnvValue([string]$File, [string]$Key, [string]$Value) {
    $lines = @()
    if (Test-Path -LiteralPath $File -PathType Leaf) {
        $lines = [IO.File]::ReadAllLines((Resolve-Path -LiteralPath $File))
    }

    $result = New-Object System.Collections.Generic.List[string]
    $prefix = "$Key="
    $found = $false
    foreach ($line in $lines) {
        if ($line.StartsWith($prefix, [StringComparison]::Ordinal)) {
            if (-not $found) {
                $result.Add("$Key=$Value")
                $found = $true
            }
            continue
        }
        $result.Add($line)
    }
    if (-not $found) {
        $result.Add("$Key=$Value")
    }

    $temporary = "$File.tmp.$PID"
    $newLines = $result.ToArray()
    Write-Utf8File -File $temporary -Lines $newLines
    Move-Item -LiteralPath $temporary -Destination $File -Force
}

function Initialize-EnvSecret([string]$File, [string]$Key) {
    $value = Get-EnvValue -File $File -Key $Key
    if ([string]::IsNullOrEmpty($value) -or $value -eq "sk-") {
        Write-EnvValue -File $File -Key $Key -Value ("sk-" + (Get-RandomSecret))
        Write-Success "Generated $Key in $File."
    }
}

function Resolve-ProjectName {
    param(
        [string]$Explicit,
        [string]$Fallback,
        [string]$File
    )
    if (-not [string]::IsNullOrWhiteSpace($Explicit)) {
        return $Explicit.Trim()
    }
    $fromProcess = [Environment]::GetEnvironmentVariable("COMPOSE_PROJECT_NAME", "Process")
    if (-not [string]::IsNullOrWhiteSpace($fromProcess)) {
        return $fromProcess.Trim()
    }
    if (-not [string]::IsNullOrWhiteSpace($File) -and (Test-Path -LiteralPath $File -PathType Leaf)) {
        $fromFile = Get-EnvValue -File $File -Key "COMPOSE_PROJECT_NAME"
        if (-not [string]::IsNullOrWhiteSpace($fromFile)) {
            return $fromFile.Trim()
        }
    }
    return $Fallback
}

function Get-EffectiveSetting([string]$Key, [string]$Fallback) {
    $value = [Environment]::GetEnvironmentVariable($Key, "Process")
    if (-not [string]::IsNullOrEmpty($value)) {
        return $value
    }
    $value = Get-EnvValue -File $script:SettingsFile -Key $Key
    if ([string]::IsNullOrEmpty($value) -and $script:Mode -eq "demo") {
        $value = Get-EnvValue -File ".env.example" -Key $Key
    }
    if ([string]::IsNullOrEmpty($value)) {
        return $Fallback
    }
    return $value
}

function Test-ProviderConfiguration([string]$File) {
    $deepseekModel = Get-EnvValue -File $File -Key "LITELLM_DEEPSEEK_MODEL"
    $deepseekKey = Get-EnvValue -File $File -Key "LITELLM_DEEPSEEK_API_KEY"
    $localModel = Get-EnvValue -File $File -Key "LITELLM_LOCAL_MODEL"
    $localBase = Get-EnvValue -File $File -Key "LITELLM_LOCAL_API_BASE"
    $chatgptModel = Get-EnvValue -File $File -Key "LITELLM_CHATGPT_MODEL"

    if ((-not [string]::IsNullOrEmpty($deepseekModel) -and [string]::IsNullOrEmpty($deepseekKey)) -or
        ([string]::IsNullOrEmpty($deepseekModel) -and -not [string]::IsNullOrEmpty($deepseekKey))) {
        throw "LITELLM_DEEPSEEK_MODEL and LITELLM_DEEPSEEK_API_KEY must both be set or both be empty."
    }
    if ((-not [string]::IsNullOrEmpty($localModel) -and [string]::IsNullOrEmpty($localBase)) -or
        ([string]::IsNullOrEmpty($localModel) -and -not [string]::IsNullOrEmpty($localBase))) {
        throw "LITELLM_LOCAL_MODEL and LITELLM_LOCAL_API_BASE must both be set or both be empty."
    }
    if ([string]::IsNullOrEmpty($deepseekModel) -and
        [string]::IsNullOrEmpty($localModel) -and
        [string]::IsNullOrEmpty($chatgptModel)) {
        throw "Configure at least one provider: DeepSeek, ChatGPT/Codex, or a local OpenAI-compatible model."
    }
}

function Get-OptionLabel([string]$Value) {
    switch ($Value) {
        "production" { return "Production" }
        "demo" { return "Demo / presentation" }
        "up" { return "Start or update the environment" }
        "down" { return "Stop the environment" }
        "restart" { return "Restart the environment" }
        "status" { return "Show service status" }
        "logs" { return "Follow service logs" }
        "delete" { return "Delete this environment" }
        default { return $Value }
    }
}

function Select-Choice([string]$Prompt, [string[]]$Options) {
    Write-Section $Prompt
    for ($index = 0; $index -lt $Options.Count; $index++) {
        Write-Host ("  {0}) {1}" -f ($index + 1), (Get-OptionLabel $Options[$index]))
    }
    while ($true) {
        $selection = Read-Host "Select [1-$($Options.Count)]"
        $number = 0
        if ([int]::TryParse($selection, [ref]$number) -and $number -ge 1 -and $number -le $Options.Count) {
            return $Options[$number - 1]
        }
        Write-ArtexWarning "Invalid choice. Enter a number from 1 to $($Options.Count)."
    }
}

function Invoke-DockerCommand {
    param(
        [Parameter(Mandatory = $true)]
        [string[]]$Arguments,
        [switch]$Quiet
    )

    $capturedOutput = @()
    $exitCode = 0
    $previousPreference = $ErrorActionPreference
    try {
        # See Test-DockerCommand: Docker progress on stderr is not a failure.
        # The native exit code remains the only success/failure authority.
        $ErrorActionPreference = "Continue"
        if ($Quiet) {
            $capturedOutput = @(& docker @Arguments 2>&1)
        }
        else {
            & docker @Arguments
        }
        $exitCode = $LASTEXITCODE
    }
    finally {
        $ErrorActionPreference = $previousPreference
    }

    if ($exitCode -ne 0) {
        if ($Quiet -and $capturedOutput.Count -gt 0) {
            [Console]::Error.WriteLine("")
            [Console]::Error.WriteLine("Docker output:")
            foreach ($line in $capturedOutput) {
                [Console]::Error.WriteLine([string]$line)
            }
        }
        throw "Docker command failed with exit code ${exitCode}: docker $($Arguments -join ' ')"
    }
}

function Invoke-Compose {
    param(
        [Parameter(Mandatory = $true)]
        [string[]]$Arguments,
        [switch]$Quiet
    )

    $dockerArguments = @("compose") + $script:ComposeArguments + $Arguments
    Invoke-DockerCommand -Arguments $dockerArguments -Quiet:$Quiet
}

function Initialize-ChatGPTAuthVolume {
    Invoke-Compose -Arguments @("--profile", "chatgpt-auth", "run", "--rm", "chatgpt-auth-permissions") -Quiet
}

function Test-ChatGPTAuth {
    $dockerArguments = @("compose") + $script:ComposeArguments +
        @("--profile", "chatgpt-auth", "run", "--rm", "--no-deps", "chatgpt-auth", "/app/validate_chatgpt_auth.py")
    return (Test-DockerCommand -Arguments $dockerArguments)
}

function Initialize-ChatGPTSubscription {
    $current = Get-EnvValue -File $script:SettingsFile -Key "LITELLM_CHATGPT_MODEL"
    if (Test-InteractiveTerminal) {
        Write-Section "Optional AI provider"
        Write-Host "  Add a ChatGPT/Codex subscription alongside the provider in $($script:SettingsFile)?"
        Write-Host "  The OAuth token stays in a dedicated Docker volume." -ForegroundColor DarkGray
        Write-Host ""
        $answer = Read-Host "Enable ChatGPT/Codex? [y/N]"
        if ($answer -match "^[Yy]$") {
            if ([string]::IsNullOrEmpty($current)) {
                $current = "chatgpt/gpt-5.6-sol"
            }
            Write-Info "Building the pinned LiteLLM image used by the authentication flow..."
            Invoke-Compose -Arguments @("build", "llm-gateway") -Quiet
            Write-Info "Preparing the protected authentication volume..."
            Initialize-ChatGPTAuthVolume
            if (Test-ChatGPTAuth) {
                Write-Success "Reusing the existing ChatGPT/Codex authentication."
            }
            else {
                Write-Info "Open the URL below, sign in to ChatGPT, and enter the device code."
                Write-Host ""
                Invoke-Compose -Arguments @("--profile", "chatgpt-auth", "run", "--rm", "chatgpt-auth")
                # The authentication container validates the persisted file
                # before it exits successfully. Avoid a second Compose run:
                # Windows PowerShell 5.1 can alter native argument boundaries.
                Write-Success "ChatGPT/Codex authentication verified."
            }
            Write-EnvValue -File $script:SettingsFile -Key "LITELLM_CHATGPT_MODEL" -Value $current
            Write-Success "Enabled the additional LiteLLM route: artex-codex."
        }
        else {
            Write-EnvValue -File $script:SettingsFile -Key "LITELLM_CHATGPT_MODEL" -Value ""
            Write-Info "ChatGPT/Codex disabled; any existing authentication volume was preserved."
        }
    }
    elseif (-not [string]::IsNullOrEmpty($current)) {
        Invoke-Compose -Arguments @("build", "llm-gateway") -Quiet
        Initialize-ChatGPTAuthVolume
        if (-not (Test-ChatGPTAuth)) {
            throw "LITELLM_CHATGPT_MODEL is configured but no valid authentication exists. Run .\deploy.ps1 $($script:Mode) up interactively."
        }
    }
}

function Invoke-Main {
    Write-Banner
    Test-ContainerRuntime

    if ($script:Mode -notin @("production", "demo")) {
        if (-not (Test-InteractiveTerminal)) {
            throw "Specify the environment in non-interactive mode: production or demo."
        }
        $script:Mode = Select-Choice -Prompt "Environment" -Options @("production", "demo")
    }

    if ($script:Action -notin @("up", "down", "restart", "status", "logs", "delete")) {
        if (-not (Test-InteractiveTerminal)) {
            throw "Specify the action in non-interactive mode: up, down, restart, status, logs, or delete."
        }
        $script:Action = Select-Choice -Prompt "Action" -Options @("up", "down", "restart", "status", "logs", "delete")
    }

    $files = @("-f", "compose.yaml")
    $envArguments = @()
    $script:SettingsFile = ".env"

    if ($script:Mode -eq "demo") {
        $files += @("-f", "deploy/compose/demo.yaml")
        if (-not (Test-Path -LiteralPath ".env.demo" -PathType Leaf)) {
            $demoLines = @(
                "POSTGRES_PASSWORD=$(Get-RandomSecret)",
                "LITELLM_POSTGRES_PASSWORD=$(Get-RandomSecret)",
                "LITELLM_MASTER_KEY=sk-$(Get-RandomSecret)",
                "LITELLM_SALT_KEY=sk-$(Get-RandomSecret)",
                "LLM_SHIELD_API_KEY=sk-$(Get-RandomSecret)",
                "LLM_SHIELD_ENCRYPTION_KEY=sk-$(Get-RandomSecret)",
                "SEARXNG_SECRET=sk-$(Get-RandomSecret)"
            )
            Write-Utf8File -File ".env.demo" -Lines $demoLines
            Write-Success "Created isolated demo credentials in .env.demo."
        }
        Initialize-EnvSecret -File ".env.demo" -Key "LLM_SHIELD_API_KEY"
        Initialize-EnvSecret -File ".env.demo" -Key "LLM_SHIELD_ENCRYPTION_KEY"
        Initialize-EnvSecret -File ".env.demo" -Key "SEARXNG_SECRET"
        $script:SettingsFile = ".env.demo"
        $envArguments = @("--env-file", ".env.example", "--env-file", ".env.demo")
    }
    else {
        if (-not (Test-Path -LiteralPath ".env" -PathType Leaf)) {
            throw "Production requires .env. Copy .env.example to .env and configure the secrets and at least one LiteLLM route."
        }
        Initialize-EnvSecret -File ".env" -Key "LLM_SHIELD_API_KEY"
        Initialize-EnvSecret -File ".env" -Key "LLM_SHIELD_ENCRYPTION_KEY"
        Initialize-EnvSecret -File ".env" -Key "SEARXNG_SECRET"
        $envArguments = @("--env-file", ".env")
        foreach ($key in @("POSTGRES_PASSWORD", "LITELLM_POSTGRES_PASSWORD", "LITELLM_MASTER_KEY", "LITELLM_SALT_KEY", "LLM_SHIELD_API_KEY", "LLM_SHIELD_ENCRYPTION_KEY", "SEARXNG_SECRET")) {
            $value = Get-EnvValue -File ".env" -Key $key
            if ([string]::IsNullOrEmpty($value) -or $value -eq "sk-") {
                throw "Production setting $key is missing in .env."
            }
        }
    }

    if ($script:Mode -eq "demo") {
        $project = Resolve-ProjectName -Explicit $env:ARTEX_DEMO_PROJECT_NAME -Fallback "artex-demo" -File $script:SettingsFile
    }
    else {
        $project = Resolve-ProjectName -Explicit $env:ARTEX_PROJECT_NAME -Fallback "artex" -File $script:SettingsFile
    }
    $script:ComposeArguments = $envArguments + @("--project-name", $project) + $files

    if ($script:Action -eq "up") {
        Initialize-ChatGPTSubscription
        if ($script:Mode -eq "production") {
            Test-ProviderConfiguration -File ".env"
        }
    }
    elseif ($script:Action -eq "restart" -and $script:Mode -eq "production") {
        Test-ProviderConfiguration -File ".env"
    }

    switch ($script:Action) {
        "up" {
            Write-Section "Deploying $project"
            Write-Info "Building images and waiting for healthy services..."
            Invoke-Compose -Arguments @("up", "-d", "--build", "--wait")
            Write-Section "Ready"
            $artexBind = Get-EffectiveSetting -Key "ARTEX_HTTPS_BIND" -Fallback "127.0.0.1:8787"
            $litellmBind = Get-EffectiveSetting -Key "LITELLM_HTTPS_BIND" -Fallback "127.0.0.1:4000"
            $searxngBind = Get-EffectiveSetting -Key "SEARXNG_HTTPS_BIND" -Fallback "127.0.0.1:8080"
            Write-Host ("  {0,-12} https://{1}" -f "Artex", $artexBind) -ForegroundColor Cyan
            Write-Host ("  {0,-12} https://{1}/ui/" -f "LiteLLM", $litellmBind) -ForegroundColor Cyan
            Write-Host ("  {0,-12} https://{1}" -f "SearXNG", $searxngBind) -ForegroundColor Cyan
            Write-ArtexWarning "The bundled TLS certificate is self-signed; trust it only on this workstation."
        }
        "down" {
            Write-Section "Stopping $project"
            Invoke-Compose -Arguments @("down")
            Write-Success "Environment stopped. Persistent volumes were preserved."
        }
        "restart" {
            Write-Section "Restarting $project"
            Invoke-Compose -Arguments @("down")
            Invoke-Compose -Arguments @("up", "-d", "--build", "--wait")
            Write-Success "Environment restarted and healthy."
        }
        "status" {
            Write-Section "Service status - $project"
            Invoke-Compose -Arguments @("ps")
        }
        "logs" {
            Write-Section "Live logs - $project"
            Write-Info "Press Ctrl+C to stop following logs."
            Invoke-Compose -Arguments @("logs", "-f", "--tail=200")
        }
        "delete" {
            if (Test-InteractiveTerminal) {
                Write-Section "Delete $project"
                Write-ArtexWarning "This removes the project's containers, networks, and persistent volumes."
                $answer = Read-Host "Type y to confirm [y/N]"
                if ($answer -notmatch "^[Yy]$") {
                    Write-Info "Canceled. No resources were changed."
                    return
                }
            }
            elseif ($env:ARTEX_CONFIRM_DELETE -ne "yes") {
                throw "Non-interactive deletion requires ARTEX_CONFIRM_DELETE=yes."
            }
            Invoke-Compose -Arguments @("down", "--volumes", "--remove-orphans")
            Write-Success "Deleted only resources owned by Compose project '$project'."
        }
    }
}

try {
    Invoke-Main
}
catch {
    Write-Failure $_.Exception.Message
    exit 1
}
