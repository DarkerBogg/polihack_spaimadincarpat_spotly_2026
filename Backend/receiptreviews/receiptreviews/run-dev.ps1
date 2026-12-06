# run-dev.ps1 - local secrets. Do NOT commit this file.
$env:RR_DB_DSN       = 'app:qboc4321@tcp(127.0.0.1:3306)/app_demo'
$env:RR_JWT_SECRET   = 't084GyIxJtwwTVE8m3l91hQ92qgfP/clCPS3T731NrjsoC7vUmYtccFNPVY/IA+L'
$env:RR_MAPS_API_KEY = '53655b0c7731471db5e740ff418348d7'

go run ./cmd/server -config config.jsonc