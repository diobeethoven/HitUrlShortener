variable "profile" {
  description = "lite (15 GB of VM RAM, no redundancy) or full (42 GB, HA)."
  type        = string
  default     = "lite"
  validation {
    condition     = contains(["lite", "full"], var.profile)
    error_message = "profile must be lite or full."
  }
}

variable "node_name" {
  type    = string
  default = "pve"
}

variable "ssh_public_key" {
  description = "Public key installed for the ops user."
  type        = string
}

variable "insecure_tls" {
  description = "Accept the self-signed certificate of a lab Proxmox."
  type        = bool
  default     = false
}

variable "wan_bridge" {
  type    = string
  default = "vmbr0"
}

variable "lan_bridge" {
  description = "VLAN-aware bridge without a physical port."
  type        = string
  default     = "vmbr1"
}

variable "vm_datastore" {
  type    = string
  default = "local-lvm"
}

variable "image_datastore" {
  type    = string
  default = "local"
}

variable "image_url" {
  type    = string
  default = "https://cloud.debian.org/images/cloud/trixie/latest/debian-13-genericcloud-amd64.qcow2"
}
