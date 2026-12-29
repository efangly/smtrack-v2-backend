# Backfill tenant (ADR-0004)

The `20261031000000_device_tenant_and_department` migration adds `devices.tenant_id` as
`NULL`. This script fills it from the auth-service database,
where every former ward ID is a department ID with a `tenant_id`.

```bash
AUTH_DATABASE_URL=postgresql://... npm run backfill:tenant -- --dry-run   # count only
AUTH_DATABASE_URL=postgresql://... npm run backfill:tenant                # write
```

What it does:

| Target | Change |
|---|---|
| `devices` with `tenant_id IS NULL` | set to the tenant of their `department_id` |
| `device_audit` / `user_audit` (`entity_type = 'device'`) snapshots of those devices | add `tenantId` where missing, so the read-time diff (ADR-0001) does not show a change nobody made |

It is safe to re-run: it only touches devices that still have no tenant.

Departments the auth service does not know are listed at the end and left alone — those
devices stay visible to SUPER/SERVICE only until their `departmentId` is corrected.
