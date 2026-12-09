ARG PHP_BASE=php:8.3-cli-alpine
FROM ${PHP_BASE}

WORKDIR /site
COPY bootstrap.php /opt/dianhui/bootstrap.php
USER 65534:65534
ENTRYPOINT ["php"]
