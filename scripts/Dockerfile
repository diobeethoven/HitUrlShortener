FROM alpine:3.22
RUN apk add --no-cache ansible-core haproxy openssl py3-yaml py3-cryptography openssh-client \
 && ansible-galaxy collection install community.crypto ansible.posix -p /usr/share/ansible/collections
