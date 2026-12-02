package domain

// BuiltInRoles defines standard ERP RBAC templates per tenant.
var BuiltInRoles = map[string][]string{
	"TENANT_ADMIN": {
		"*",
	},
	"INVENTORY_MANAGER": {
		"inventory:item:read", "inventory:item:create", "inventory:item:update",
		"inventory:stock:in", "inventory:stock:adjust", "reports:inventory:read",
	},
	"CASHIER": {
		"inventory:item:read", "sales:invoice:create", "sales:invoice:read",
		"khatabook:customer:read", "khatabook:entry:create",
	},
	"ACCOUNTANT": {
		"inventory:item:read", "inventory:cost:read", "sales:invoice:read",
		"khatabook:customer:read", "khatabook:entry:read",
		"reports:sales:read", "reports:inventory:read", "reports:profit:read", "audit:log:read",
	},
}
