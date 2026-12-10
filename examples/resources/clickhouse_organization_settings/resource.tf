resource "clickhouse_organization_settings" "this" {
  # Enable core dumps collection for services in the organization
  core_dumps_enabled = true

  # TURN ON PCI COMPLIANCE, NEEDED FOR SERVICES WITH compliance_type = "pci", REQUIRES THE ENTERPRISE TIER.
  pci_enabled = true
}
