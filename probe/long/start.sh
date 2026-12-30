exec node /server.js "$(head -c 100000 /dev/zero | tr '\0' A)" end
