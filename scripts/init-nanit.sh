#!/bin/bash

# Script Defaults
DEBUG=false
SESSION_REVISION=3 # Keep in sync with value in pkg/session/session.go

# Read command line flags
while getopts ":d" o; do
    case "${o}" in
        d)
            DEBUG=true
            ;;
        *)
            ;;
    esac
done
shift $((OPTIND-1))

if [ "$DEBUG" = true ] ; then
    echo "Running script in debug mode..."
fi

read -p 'Nanit Email: ' EMAIL
read -sp 'Nanit Password: ' PASSWORD

# Check if jq is installed
if ! command -v jq &> /dev/null; then
  echo "jq is not installed. Installing..."

  # Install jq using the appropriate package manager for your system
  if [[ -f /etc/os-release ]]; then
    # For systems using systemd
    . /etc/os-release
    case "$ID" in
      debian|ubuntu|raspbian)
        sudo apt-get update && sudo apt-get install -y jq
        ;;
      centos|fedora|rhel)
        sudo yum install -y jq
        ;;
      *)
        echo "Unsupported distribution. Please install jq manually."
        exit 1
        ;;
    esac
  else
    echo "Unable to determine operating system. Please install jq manually."
    exit 1
  fi
fi

# TODO: show json and disable --silent in curl when debug flag is present
LOGIN=$(jq -n --arg email "$EMAIL" --arg password "$PASSWORD" '{email: $email, password: $password, channel: "email"}' | curl --silent --header 'nanit-api-version: 1' --header 'Content-Type: application/json' -d@- https://api.nanit.com/login)

if [ "$DEBUG" = true ] ; then
    echo "LOGIN Result: $LOGIN"
fi

MFA_TOKEN=$(echo $LOGIN | jq .mfa_token)

if [ -z "$MFA_TOKEN" ] || [ "$MFA_TOKEN" = "null" ]; then
    echo -e "\n\nNanit did not start the login. Its answer was:" >&2
    echo "$LOGIN" >&2
    echo "Check the email address and password. If the answer mentions too many requests, wait a while and try again." >&2
    exit 1
fi

if [ "$DEBUG" = true ] ; then
    echo "MFA_TOKEN Result: $MFA_TOKEN"
fi

echo -e "\n"

read -p 'Code (check your email), e.g. 0000: ' MFA_CODE

# The code is sent as text, so a leading zero is kept. Quotes around it, which this script used to require,
# are still accepted.
MFA_CODE=$(echo "$MFA_CODE" | tr -d "\"' \t\r")

# TODO: show json and disable --silent in curl when debug flag is present
BODY=$(jq -n --arg email "$EMAIL" --arg password "$PASSWORD" --arg mfa_code "$MFA_CODE" --argjson mfa_token "$MFA_TOKEN" '{email: $email, password: $password, mfa_token: $mfa_token, mfa_code: $mfa_code, channel: "email"}' | curl --silent --header 'nanit-api-version: 1' --header 'Content-Type: application/json' -d@- https://api.nanit.com/login)

if [ "$DEBUG" = true ] ; then
    echo "BODY Result: $BODY"
fi

REFRESH_TOKEN=$(echo $BODY | jq -r .refresh_token)

if [ "$DEBUG" = true ] ; then
    echo "REFRESH_TOKEN Result: $REFRESH_TOKEN"
fi

if [ -z "$REFRESH_TOKEN" ] || [ "$REFRESH_TOKEN" = "null" ]; then
    echo -e "\nNanit did not accept the login, so no session was saved. Its answer was:" >&2
    echo "$BODY" >&2
    echo "Check the code and run this again for a new one." >&2
    exit 1
fi

SESSION_JSON='{"revision":'$SESSION_REVISION',"authToken":'$MFA_TOKEN',"refreshToken":"'$REFRESH_TOKEN'"}'

if [ "$DEBUG" = true ] ; then
    echo "SESSION_JSON Result: $SESSION_JSON"
fi

# The file holds tokens that give full access to the account, so a new
# file is created readable by its owner only. A file that exists keeps its
# mode, as it does when the program saves it.
umask 077

echo "$SESSION_JSON" > /data/session.json

echo "Logged in. Session saved to /data/session.json"
