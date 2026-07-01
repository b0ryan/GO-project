# Smoke test for bank-service API
$Base = "http://localhost:8080"
$Failed = 0
$Passed = 0

function Test-Step {
    param([string]$Name, [scriptblock]$Action)
    try {
        & $Action
        Write-Host "[PASS] $Name" -ForegroundColor Green
        $script:Passed++
    } catch {
        Write-Host "[FAIL] $Name - $($_.Exception.Message)" -ForegroundColor Red
        if ($_.ErrorDetails.Message) { Write-Host "       $($_.ErrorDetails.Message)" -ForegroundColor Red }
        $script:Failed++
    }
}

Write-Host "`n=== Bank Service Smoke Test ===`n" -ForegroundColor Cyan

$ts = [DateTimeOffset]::UtcNow.ToUnixTimeSeconds()
$Username = "smoke_$ts"
$Email = "smoke+$ts@test.local"
$Password = "password123"

$Token = $null
$AccountId = $null
$CardId = $null
$CreditId = $null

Test-Step "POST /register" {
    $body = @{ username = $Username; email = $Email; password = $Password } | ConvertTo-Json
    $r = Invoke-RestMethod -Uri "$Base/register" -Method POST -Body $body -ContentType "application/json"
    if (-not $r.token) { throw "no token in response" }
    $script:Token = $r.token
}

$Headers = @{ Authorization = "Bearer $Token" }

Test-Step "POST /login" {
    $body = @{ email = $Email; password = $Password } | ConvertTo-Json
    $r = Invoke-RestMethod -Uri "$Base/login" -Method POST -Body $body -ContentType "application/json"
    if (-not $r.token) { throw "no token" }
}

Test-Step "POST /accounts" {
    $r = Invoke-RestMethod -Uri "$Base/accounts" -Method POST -Headers $Headers
    if (-not $r.id) { throw "no account id" }
    $script:AccountId = $r.id
}

Test-Step "GET /accounts" {
    $r = Invoke-RestMethod -Uri "$Base/accounts" -Method GET -Headers $Headers
    if ($r.Count -lt 1) { throw "no accounts returned" }
}

Test-Step "POST /accounts/{id}/deposit" {
    $body = @{ amount = 50000 } | ConvertTo-Json
    $r = Invoke-RestMethod -Uri "$Base/accounts/$AccountId/deposit" -Method POST -Headers $Headers -Body $body -ContentType "application/json"
    if ($r.balance -ne 50000) { throw "balance expected 50000, got $($r.balance)" }
}

Test-Step "GET /accounts/{id}" {
    $r = Invoke-RestMethod -Uri "$Base/accounts/$AccountId" -Method GET -Headers $Headers
    if ($r.balance -ne 50000) { throw "wrong balance" }
}

Test-Step "POST /cards" {
    $body = @{ account_id = $AccountId } | ConvertTo-Json
    $r = Invoke-RestMethod -Uri "$Base/cards" -Method POST -Headers $Headers -Body $body -ContentType "application/json"
    if (-not $r.id) { throw "no card id" }
    if (-not $r.cvv) { throw "cvv not returned on issue" }
    $script:CardId = $r.id
    $script:CardCVV = $r.cvv
}

Test-Step "POST /cards/{id}/pay" {
    $body = @{ amount = 100; cvv = $script:CardCVV } | ConvertTo-Json
    $r = Invoke-RestMethod -Uri "$Base/cards/$CardId/pay" -Method POST -Headers $Headers -Body $body -ContentType "application/json"
    if ($r.message -ne "payment successful") { throw "card payment failed" }
}

Test-Step "GET /cards" {
    $r = Invoke-RestMethod -Uri "$Base/cards" -Method GET -Headers $Headers
    if ($r.Count -lt 1) { throw "no cards" }
}

Test-Step "GET /cards/{id}" {
    $r = Invoke-RestMethod -Uri "$Base/cards/$CardId" -Method GET -Headers $Headers
    if (-not $r.number) { throw "no card number" }
}

Test-Step "POST /accounts (second)" {
    $r = Invoke-RestMethod -Uri "$Base/accounts" -Method POST -Headers $Headers
    $script:Account2Id = $r.id
    if (-not $r.id) { throw "no second account" }
}

Test-Step "POST /transfer" {
    $body = @{ from_account_id = $AccountId; to_account_id = $script:Account2Id; amount = 1000 } | ConvertTo-Json
    $r = Invoke-RestMethod -Uri "$Base/transfer" -Method POST -Headers $Headers -Body $body -ContentType "application/json"
    if ($r.message -ne "transfer completed") { throw "transfer failed" }
}

Test-Step "GET /analytics" {
    $r = Invoke-RestMethod -Uri "$Base/analytics" -Method GET -Headers $Headers
    if ($null -eq $r.monthly_income) { throw "no analytics data" }
}

Test-Step "GET /accounts/{id}/predict" {
    $r = Invoke-RestMethod -Uri "$Base/accounts/$AccountId/predict?days=30" -Method GET -Headers $Headers
    if ($r.predictions.Count -lt 1) { throw "no predictions" }
}

Test-Step "GET /key-rate" {
    $r = Invoke-RestMethod -Uri "$Base/key-rate" -Method GET -Headers $Headers
    if ($r.rate -le 0) { throw "invalid rate" }
}

Test-Step "POST /credits" {
    $body = @{ account_id = $AccountId; principal = 10000; term_months = 6 } | ConvertTo-Json
    $r = Invoke-RestMethod -Uri "$Base/credits" -Method POST -Headers $Headers -Body $body -ContentType "application/json"
    if (-not $r.id) { throw "no credit id" }
    $script:CreditId = $r.id
}

Test-Step "GET /credits" {
    $r = Invoke-RestMethod -Uri "$Base/credits" -Method GET -Headers $Headers
    if ($r.Count -lt 1) { throw "no credits" }
}

Test-Step "GET /credits/{id}/schedule" {
    $r = Invoke-RestMethod -Uri "$Base/credits/$CreditId/schedule" -Method GET -Headers $Headers
    if ($r.Count -lt 1) { throw "no schedule entries" }
}

Test-Step "POST /accounts/{id}/withdraw" {
    $body = @{ amount = 500 } | ConvertTo-Json
    $r = Invoke-RestMethod -Uri "$Base/accounts/$AccountId/withdraw" -Method POST -Headers $Headers -Body $body -ContentType "application/json"
    if ($r.balance -le 0) { throw "withdraw failed" }
}

Test-Step "Unauthorized without token" {
    try {
        Invoke-RestMethod -Uri "$Base/accounts" -Method GET -ErrorAction Stop
        throw "should have returned 401"
    } catch {
        if ($_.Exception.Response.StatusCode -ne 401) { throw "expected 401, got $($_.Exception.Response.StatusCode)" }
    }
}

Write-Host "`n=== Results: $Passed passed, $Failed failed ===`n" -ForegroundColor Cyan
if ($Failed -gt 0) { exit 1 }
