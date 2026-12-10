resource "clickhouse_organization_settings" "this" {
  # Enable core dumps collection for services in the organization
  core_dumps_enabled = true

  # Turn on PCI compliance, needed for services with compliance_type = "pci", requires the Enterprise tier.
  pci_enabled = true
}
