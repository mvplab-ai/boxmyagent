# Reporting a security concern

Treat unintended access to another sandbox, exposed credentials, an unconfirmed writer being replaced, or a command executing twice after an uncertain result as potentially sensitive. Stop the reproduction once you have enough evidence to explain the concern.

## Send a confidential report

Use [GitHub private vulnerability reporting](https://github.com/mvplab-ai/boxmyagent/security/advisories/new) for confidential reports. Check that the destination is the BoxMyAgent repository under MVPLAB AI. Use your own test project and share the smallest reproduction you can.

Issues, pull requests and discussions are public. Keep suspected vulnerabilities, credentials and technical details out of them. If the private form is unavailable, keep the evidence offline and ask a maintainer to restore confidential reporting without describing the problem publicly.

## What to include

- The source revision or build version, guest and host operating systems, backend and relevant configuration choices.
- A short description of the expected boundary, what crossed it, the potential impact and whether it still happens.
- Minimal steps using synthetic data in an environment you control. Identify which operation or generation was involved when relevant.
- Any immediate containment action and a safe way for the maintainer to follow up.

Redact bearer tokens, master keys, environment dumps, personal data and private endpoints. Withhold raw logs, guest memory, snapshots and private source. Agree on a secure transfer method if a maintainer needs additional evidence.

## If a deployment may be affected

Stop new work on the affected host. Have the operator revoke exposed credentials and separately check for active commands. Keep uncertain workspaces quarantined. Preserve the original records in restricted storage and verify that every former writer has stopped before reusing any volume. Avoid replaying an interrupted command to see what happens.

The [deployment checks](docs/security.md) cover service identity, storage, network controls and optional runtime qualification. The development backend is for trusted fixtures. Public exposure and mutually untrusted tenants require separate review.

## Maintainer checks

Restrict access to the report, acknowledge receipt privately and verify the affected revision in isolation. Test a correction against the original failure and adjacent recovery paths. Coordinate any disclosure with the reporter and the organization administrator. Before changing repository visibility, verify an independent reporter can submit a confidential report and receive a private reply.
