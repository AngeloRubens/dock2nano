FROM busybox:1.36
RUN mkdir /a /b && printf '#!/bin/sh\necho first-not-executable\n' > /a/docker-entrypoint.sh && chmod 0644 /a/docker-entrypoint.sh && printf '#!/bin/sh\necho second-executable\n' > /b/docker-entrypoint.sh && chmod 0755 /b/docker-entrypoint.sh
ENV PATH=/a:/b:/bin
ENTRYPOINT ["docker-entrypoint.sh"]
