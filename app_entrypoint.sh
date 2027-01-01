#!/usr/bin/env bash
set -eu
set -o pipefail

# The Java event processor posts device info to this application's config API on
# heartbeats, over a pooled HTTP/1.1 connection. The server closes idle
# keep-alive connections without sending a response, and never advertises that
# idle timeout, so the client must retire pooled sockets first or a post can fail
# with (the JDK usually recovers by itself; a logged WARN means it did not):
#   java.io.IOException: HTTP/1.1 header parser received no bytes
# Keep this well below the server's keep-alive timeout
# (API_KEEP_ALIVE_SECONDS, 60s by default, in app/__main__.py).
export JAVA_TOOL_OPTIONS="${JAVA_TOOL_OPTIONS:-} -Djdk.httpclient.keepalive.timeout=${JAVA_CLIENT_KEEPALIVE_SECONDS:-2}"

# Refresh local SQLite
/opt/app/backup_db.sh time

# Select the backend implementation. Accept the common quoted spellings from
# env files as well as the bare value; USE_GO_APP defaults to false so the
# existing Java application continues to run unless explicitly enabled.
USE_GO_APP_VALUE="${USE_GO_APP:-false}"
USE_GO_APP_VALUE="${USE_GO_APP_VALUE//\"/}"
USE_GO_APP_VALUE="${USE_GO_APP_VALUE//\'/}"
USE_GO_APP_VALUE="$(printf '%s' "$USE_GO_APP_VALUE" | tr '[:upper:]' '[:lower:]')"

if [ "$USE_GO_APP_VALUE" == "true" ]; then
  export RUN_JAVA_APP=false
  export RUN_GO_BINARY=true
else
  export RUN_JAVA_APP=true
  export RUN_GO_BINARY=false
fi

# The base entrypoint may already have added a Java program from RUN_JAVA_APP.
# Rebuild the choice here so switching USE_GO_APP cannot leave both programs or
# neither program configured.
awk '
  /^\[program:japp\]$/ { skip=1; next }
  skip && /^$/ { skip=0; next }
  skip { next }
  { print }
' /opt/app/supervisord.conf > /opt/app/supervisord.conf.new
mv /opt/app/supervisord.conf.new /opt/app/supervisord.conf

if [ "$USE_GO_APP_VALUE" == "true" ]; then
  cat << EOF >> /opt/app/supervisord.conf
[program:gobin]
command=/opt/app/event-processor
directory=/opt/app/
user=app
autorestart=unexpected
stopwaitsecs=30
stdout_events_enabled=true
stdout_logfile=/dev/stdout
stdout_logfile_maxbytes=0
stderr_events_enabled=true
stderr_logfile=/dev/stderr
stderr_logfile_maxbytes=0
redirect_stderr=false
EOF
else
  cat << EOF >> /opt/app/supervisord.conf
[program:japp]
command=java -jar app.jar
directory=/opt/app/
user=app
autorestart=unexpected
stopwaitsecs=30
stdout_events_enabled=true
stdout_logfile=/dev/stdout
stdout_logfile_maxbytes=0
stderr_events_enabled=true
stderr_logfile=/dev/stderr
stderr_logfile_maxbytes=0
redirect_stderr=false
EOF
fi
