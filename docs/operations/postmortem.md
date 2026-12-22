# Postmortem: [Incident title]

Write a postmortem after data loss, a security event, a public outage, a
failed release or rollback, or a repeat failure. Keep it blameless and factual.
For a rollback, link the procedure in [rollback.md](../rollback.md).

| Field | Value |
| --- | --- |
| Date | [YYYY-MM-DD] |
| Severity | [Level] |
| Duration | [Start and end time] |
| Authors | [Names] |
| Status | Draft, Reviewed |

## Summary

[Describe what happened in two or three sentences.]

## Impact

- Users affected:
- Commands, browser, or daemon affected:
- Artifacts, state, or credentials affected:
- Cost or business impact:

## Timeline

| Time | Event |
| --- | --- |
| [HH:MM] | [Event.] |

## Contributing causes

[Describe the conditions that allowed the incident. Focus on systems,
information, and procedures. Do not blame a person.]

## Detection and response

- How was the incident detected?
- What slowed the response?
- What helped?

## Actions

| Action | Owner | Due date | Status |
| --- | --- | --- | --- |
| [Preventive action.] | [Name] | [Date] | [Open] |

## Links

- Incident ticket:
- Relevant ADR:
- Regression test:
- Rollback or document update:
- Changelog entry:
