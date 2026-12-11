FROM alpine:3.22
RUN apk add --no-cache nftables iproute2 curl
COPY router.sh /usr/local/bin/router
CMD ["sh", "/usr/local/bin/router"]
