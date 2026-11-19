# Source this file from a smoke script that uses a disposable application home.
# Keep the password and session cookie out of shell traces.
{ set +x; } 2>/dev/null

create_smoke_account() {
  smoke_password="$(od -An -N32 -tx1 /dev/urandom | tr -d '[:space:]')"
  printf '%s\n%s\n' runtime-smoke "$smoke_password" | "$1" -app-root "$2" set-password
}

login_smoke_account() {
  smoke_cookie_jar="$(
    printf '{"username":"runtime-smoke","password":"%s"}' "$smoke_password" |
      curl --disable --noproxy '*' --fail --silent --show-error --max-time 5 \
        --header 'Content-Type: application/json' --data-binary @- \
        --cookie-jar - --output /dev/null "$1/g0litellama/v1/account/login"
  )" || return
  unset smoke_password
  if [[ "$smoke_cookie_jar" != *$'\tg0litellama_session\t'* ]]; then
    printf 'Smoke login did not return a session cookie.\n' >&2
    return 1
  fi
}

smoke_curl() {
  printf '%s\n' "$smoke_cookie_jar" |
    curl --disable --noproxy '*' --fail --silent --show-error --cookie - "$@"
}
