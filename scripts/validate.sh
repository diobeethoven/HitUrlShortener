#!/usr/bin/env sh
# Validate Terraform, Ansible, rendered configs, Prometheus rules and manifests.
# Needs only Docker.
set -eu
cd "$(dirname "$0")/.."
export MSYS_NO_PATHCONV=1
repo=$(pwd -W 2>/dev/null || pwd)
run() { docker run --rm -v "$repo:/repo:ro" "$@"; }

echo "--- terraform"
run --entrypoint sh hashicorp/terraform:1.13 -ec '
  mkdir -p /tmp/w/infra && cp -r /repo/inventory /tmp/w/ && cp -r /repo/infra/terraform /tmp/w/infra/
  cd /tmp/w/infra/terraform && terraform fmt -check -diff
  terraform init -backend=false -input=false >/dev/null && terraform validate'

echo "--- ansible and rendered configs"
docker build -q -t benteng-validate scripts >/dev/null
run benteng-validate sh -ec '
  cp -r /repo /tmp/w && cd /tmp/w/infra/ansible
  export ANSIBLE_CONFIG=$PWD/ansible.cfg
  for p in lite full; do
    ansible-playbook -i ../../generated/ansible/$p.yml site.yml --syntax-check -e @group_vars/all/vault.example.yml
    rm -rf /tmp/render
    ansible-playbook -i ../../generated/ansible/$p.yml render-check.yml >/tmp/render.log || { cat /tmp/render.log; exit 1; }
    mkdir -p /etc/haproxy
    openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=t -keyout /tmp/k -out /tmp/c 2>/dev/null
    cat /tmp/c /tmp/k > /etc/haproxy/edge.pem
    for f in /tmp/render/lb*/haproxy.cfg; do haproxy -c -q -f "$f"; done
    for f in /tmp/render/db*/patroni.yml /tmp/render/k3s*/*.yaml; do python3 -c "import sys,yaml; list(yaml.safe_load_all(open(sys.argv[1])))" "$f"; done
    echo "profile $p: ok"
  done'

echo "--- prometheus"
run --entrypoint sh prom/prometheus:v3.5.0 -ec '
  cd /repo/observability/prometheus
  promtool check rules alerts.yml
  promtool test rules alerts_test.yml
  promtool check config --syntax-only prometheus.yml
  promtool check config --syntax-only /repo/lab/prometheus.yml' 

echo "--- kubernetes"
kubectl kustomize deploy/klyro | docker run --rm -i ghcr.io/yannh/kubeconform:v0.7.0 -strict -summary -
echo "all configs valid"
