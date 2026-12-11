# VMs for Benteng on Proxmox VE. All sizing and addressing comes from
# inventory/site.json; there is nothing to keep in sync by hand.
terraform {
  required_version = ">= 1.9"
  required_providers {
    proxmox = {
      source  = "bpg/proxmox"
      version = "~> 0.80"
    }
  }
}

# Credentials come from PROXMOX_VE_ENDPOINT and PROXMOX_VE_API_TOKEN.
provider "proxmox" {
  insecure = var.insecure_tls
}

locals {
  site     = jsondecode(file("${path.module}/../../inventory/site.json"))
  networks = { for n in local.site.networks : n.name => n }
  hosts    = { for h in local.site.hosts : h.name => h if contains(h.profiles, var.profile) }
  gateways = { for k, h in local.hosts : k => h if h.group == "gateway" }
  servers  = { for k, h in local.hosts : k => h if h.group != "gateway" }
  infra_ip = one([for h in local.site.hosts : h.ip if h.name == "infra1"])
  upstream = ["1.1.1.1", "9.9.9.9"]
}

resource "proxmox_virtual_environment_download_file" "debian" {
  node_name    = var.node_name
  datastore_id = var.image_datastore
  content_type = "iso"
  url          = var.image_url
  file_name    = "benteng-debian.img"
}

resource "proxmox_virtual_environment_vm" "gateway" {
  for_each  = local.gateways
  name      = each.key
  node_name = var.node_name
  tags      = ["benteng", each.value.group]

  cpu {
    cores = each.value.cores
    type  = "host"
  }
  memory {
    dedicated = each.value.memory
  }
  disk {
    datastore_id = var.vm_datastore
    file_id      = proxmox_virtual_environment_download_file.debian.id
    interface    = "scsi0"
    size         = each.value.disk
  }

  # NIC 0: uplink.
  network_device {
    bridge = var.wan_bridge
  }
  # NIC 1: HQ gateways get a trunk carrying every VLAN; the branch gateway
  # gets an access port on the branch VLAN.
  network_device {
    bridge  = var.lan_bridge
    vlan_id = each.value.site == "branch" ? local.networks["branch"].vlan : null
  }

  initialization {
    datastore_id = var.vm_datastore
    ip_config {
      ipv4 {
        address = "${each.value.wan_ip}/${split("/", local.site.wan.cidr)[1]}"
        gateway = local.site.wan.gateway
      }
    }
    dns {
      servers = local.upstream
    }
    user_account {
      username = "ops"
      keys     = [var.ssh_public_key]
    }
  }
}

resource "proxmox_virtual_environment_vm" "server" {
  for_each   = local.servers
  depends_on = [proxmox_virtual_environment_vm.gateway]
  name       = each.key
  node_name  = var.node_name
  tags       = ["benteng", each.value.group]

  cpu {
    cores = each.value.cores
    type  = "host"
  }
  memory {
    dedicated = each.value.memory
  }
  disk {
    datastore_id = var.vm_datastore
    file_id      = proxmox_virtual_environment_download_file.debian.id
    interface    = "scsi0"
    size         = each.value.disk
  }
  network_device {
    bridge  = var.lan_bridge
    vlan_id = local.networks[each.value.network].vlan
  }

  initialization {
    datastore_id = var.vm_datastore
    ip_config {
      ipv4 {
        address = "${each.value.ip}/${split("/", local.networks[each.value.network].cidr)[1]}"
        gateway = cidrhost(local.networks[each.value.network].cidr, 1)
      }
    }
    # The DNS server itself resolves through public resolvers.
    dns {
      domain  = local.site.domain
      servers = each.key == "infra1" ? local.upstream : [local.infra_ip]
    }
    user_account {
      username = "ops"
      keys     = [var.ssh_public_key]
    }
  }
}
