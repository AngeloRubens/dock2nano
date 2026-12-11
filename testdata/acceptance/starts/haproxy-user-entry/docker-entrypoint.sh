#!/bin/sh
set -e
# a script of the user, with the name of the official one: it writes the configuration (a visible
# change) before it runs the command, so it must be kept and not replaced
sed 's/@GREETING@/hello user entrypoint/' /app/haproxy.cfg.tpl > /usr/local/etc/haproxy/haproxy.cfg
exec "$@"
