set -e
case "$1" in
none) exit 0;;
env-hard) sed -i 's/if u.PasswordEnv != "" \&\& last\[u.PasswordEnv\] != ""/if last["POSTGRES_PASSWORD"] != ""/' internal/gen/hub.go;;
file-hard) sed -i 's/last\[u.PasswordFileEnv\]; u.PasswordFileEnv != "" \&\& f/last["POSTGRES_PASSWORD_FILE"]; f/' internal/gen/hub.go;;
preserve-hard) sed -i 's/names = append(names, u.PasswordEnv)/names = append(names, "POSTGRES_PASSWORD")/' internal/gen/hub.go;;
said-hard) sed -i 's/from the variable " + u.PasswordEnv + " of/from the variable POSTGRES_PASSWORD of/' internal/gen/hub.go;;
compose-env) sed -i 's/PasswordFileEnv: row.PasswordFileEnv, ComposeEnv: hc.composeEnv, Dir/PasswordFileEnv: row.PasswordFileEnv, ComposeEnv: append(hc.env, hc.composeEnv...), Dir/' cmd/hub.go;;
no-volume) sed -i 's/si.MinVolume, si.MinVolumeEvidence = part.*/_ = part/' cmd/hub.go;;
no-dir) sed -i 's/, Dir: rs.dir})/})/' cmd/hub.go;;
no-env-use) sed -i 's/PasswordEnv: row.PasswordEnv, PasswordFileEnv: row.PasswordFileEnv, PasswordFile: part/PasswordFile: part/' cmd/hub.go;;
esac
git diff --quiet -- cmd internal && { echo "mutation $1 not applied"; exit 9; }
git diff -- cmd internal
