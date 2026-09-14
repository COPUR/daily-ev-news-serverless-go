# Landing-zone controls and what they mean for a pre-G0 design

This is a design-time reference. Nothing here provisions an account, an
organizational unit, a policy or a control; the cloud tier of the pre-G0
boundary stays closed until `docs/gates/G0.md` reads `Status: Approved`
(ADR-0021), and `scripts/verify_artifacts.py` enforces that. The point of
knowing the controls now is that some of them decide whether a
CloudFormation resource can exist at all, and a design that assumes it can
be fixed after deployment cannot be.

Source: the AWS Control Tower controls reference. Identifiers, behaviours
and guidance categories are AWS's; the mapping to this platform's bill of
materials and the conflicts are this project's.

## The control model

**Behaviour** — what the control does and when:

| Behaviour | Mechanism | Acts | Status values | Design consequence |
| --- | --- | --- | --- | --- |
| Preventive | Service control, resource control and declarative policies (AWS Organizations) | On the API call | enforced / not enabled | The call is refused; nothing partial happens. Available in all Regions |
| Detective | AWS Config rules | After the resource exists | clear / in violation / not enabled | You get a finding and drift to explain. Only in Regions the landing zone supports |
| Proactive | CloudFormation hooks | Before provisioning | PASS / FAIL / SKIP | The stack fails and the resource is never created |

**Guidance** — how it is expected to be applied, independent of behaviour:

- **Mandatory** — protects the landing zone's own resources. From landing
  zone 4.0 these are no longer applied by default, which means their absence
  is now a decision someone has to make rather than an inherited default.
- **Strongly recommended** — common practice for a well-architected
  multi-account environment, applied at the OU level.
- **Elective** — commonly restricted in an enterprise; opt in per OU.

Three properties that catch people out:

1. **A control's effective area is the intersection** of the governed Regions
   with the Regions that control can deploy to. Enabling a control on an OU
   that spans three Regions may protect two of them. Assume nothing; the
   enabled-controls view and `GetEnabledControl` report the real target
   Regions.
2. **Preventive controls inherit down nested OUs.** One enabled high in the
   tree applies to everything beneath it, which is what makes an OU layout an
   architectural decision rather than an administrative one (BOM ORG-07).
3. **Controls have relationships** — alternative, complementary and mutually
   exclusive. Two controls that each look correct can be incompatible, so a
   control set is chosen as a set.

## Control objectives, and why they are the useful index

The catalogue groups controls under roughly fifty numbered control
objectives — asset inventory and classification, data retention and
disposal, backup and recovery, encryption, cryptographic key management,
identity and access management, incident response, logging and log
integrity, alerting, network architecture and filtering, vulnerability
management, malware protection, secure configuration, change management,
compliance and vendor management.

Those objectives are the natural join between a Well-Architected review and
a landing zone: a review finds a gap against an NFR, the objective names the
class of control that closes it, and the catalogue gives the specific control
that enforces it. Reviewing control-by-control instead produces a checklist
nobody can prioritise.

## Controls that touch this platform's bill of materials

Eighty-one proactive controls in the catalogue apply to services this
platform's BOM already names. They are worth reading at design time in the
order below, because the first four groups gate the request path and the
rest gate the data path.

**API Gateway — EDGE Regional REST API** (6)

| Control | Requires |
| --- | --- |
| `CT.APIGATEWAY.PR.1` | Require an Amazon API Gateway REST and WebSocket API to have logging activated |
| `CT.APIGATEWAY.PR.2` | Require an Amazon API Gateway REST API stage to have AWS X-Ray tracing activated |
| `CT.APIGATEWAY.PR.3` | Require that an Amazon API Gateway REST API stage has encryption at rest configured for cache data |
| `CT.APIGATEWAY.PR.4` | Require an Amazon API Gateway V2 stage to have access logging activated |
| `CT.APIGATEWAY.PR.5` | Require Amazon API Gateway V2 Websocket and HTTP routes to specify an authorization type |
| `CT.APIGATEWAY.PR.6` | Require an Amazon API Gateway REST domain to use a security policy that specifies a minimum TLS protocol version of TLSv1.2 |

**CloudFront — static and media delivery** (11)

| Control | Requires |
| --- | --- |
| `CT.CLOUDFRONT.PR.1` | Require an Amazon CloudFront distribution to have a default root object configured |
| `CT.CLOUDFRONT.PR.2` | Require any Amazon CloudFront distributions with Amazon S3 backed origins to have an origin access identity configured |
| `CT.CLOUDFRONT.PR.3` | Require an Amazon CloudFront distribution to have encryption in transit configured |
| `CT.CLOUDFRONT.PR.4` | Require an Amazon CloudFront distribution to have origin failover configured |
| `CT.CLOUDFRONT.PR.5` | Require any Amazon CloudFront distribution to have logging enabled |
| `CT.CLOUDFRONT.PR.6` | Require an Amazon CloudFront distribution to use custom SSL/TLS certificates |
| `CT.CLOUDFRONT.PR.7` | Require an Amazon CloudFront distribution to use SNI to serve HTTPS requests |
| `CT.CLOUDFRONT.PR.8` | Require an Amazon CloudFront distribution to encrypt traﬃc to custom origins |
| `CT.CLOUDFRONT.PR.9` | Require an Amazon CloudFront distribution to have a security policy of TLSv1.2 as a minimum |
| `CT.CLOUDFRONT.PR.10` | Require any Amazon CloudFrontdistributions with Amazon S3 backed origins to have origin access control configured |
| `CT.CLOUDFRONT.PR.11` | Require an Amazon CloudFront distribution to use updated SSL protocols between edge locations and custom origins |

**AWS WAF — edge protection** (2)

| Control | Requires |
| --- | --- |
| `CT.WAFV2.PR.1` | Require an AWS WAFV2 web ACL to be non-empty |
| `CT.WAFV2.PR.2` | Require an AWS WAFV2 rule group to be non-empty |

**Lambda — FN-API, FN-WRK, FN-EVT** (7)

| Control | Requires |
| --- | --- |
| `CT.LAMBDA.PR.2` | Require AWS Lambda function policies to prohibit public access |
| `CT.LAMBDA.PR.3` | Require an AWS Lambda function to be in a customer-managed Amazon Virtual Private Cloud (VPC) |
| `CT.LAMBDA.PR.4` | Require an AWS Lambda layer permission to grant access to an AWS organization or specific AWS account |
| `CT.LAMBDA.PR.5` | Require an AWS Lambda function URL to use AWS IAM-based authentication |
| `CT.LAMBDA.PR.6` | Require an AWS Lambda function URL CORS policy to restrict access to specific origins |
| `CT.LAMBDA.PV.1` | Require an AWS Lambda function URL to use AWS IAM-based authentication |
| `CT.LAMBDA.PV.2` | Require an AWS Lambda function or AWS Lambda function URL to be configured for access only to principals within your AWS account |

**DynamoDB — DATA-*** (2)

| Control | Requires |
| --- | --- |
| `CT.DYNAMODB.PR.1` | Require that point-in-time recovery for an Amazon DynamoDB table is activated |
| `CT.DYNAMODB.PR.2` | Require an Amazon DynamoDB table to be encrypted at rest using an AWS KMS key |

**S3 — S3-01..S3-09 including quarantine** (17)

| Control | Requires |
| --- | --- |
| `CT.S3.PR.1` | Require an Amazon S3 bucket to have block public access settings configured |
| `CT.S3.PR.2` | Require an Amazon S3 bucket to have server access logging configured |
| `CT.S3.PR.3` | Require an Amazon S3 buckets to have versioning configured and a lifecycle policy |
| `CT.S3.PR.4` | Require an Amazon S3 bucket to have event notifications configured |
| `CT.S3.PR.5` | Require that an Amazon S3 bucket does not manage user access with an access control list (ACL) |
| `CT.S3.PR.6` | Require an Amazon S3 bucket to have lifecycle policies configured |
| `CT.S3.PR.8` | Require that Amazon S3 bucket requests use Secure Socket Layer |
| `CT.S3.PR.9` | Require that an Amazon S3 bucket has S3 Object Lock activated |
| `CT.S3.PR.10` | Require an Amazon S3 bucket to have server-side encryption configured using an AWS KMS key |
| `CT.S3.PR.11` | Require an Amazon S3 bucket to have versioning enabled |
| `CT.S3.PR.12` | Require an Amazon S3 access point to have a Block Public Access (BPA) configuration with all options set to true |
| `CT.S3.PV.1` | Disallow modification of an Amazon S3 bucket that stores AWS Backup reports for |
| `CT.S3.PV.2` | Require all requests to Amazon S3 resources use authentication based on an Authorization header |
| `CT.S3.PV.3` | Require requests to Amazon S3 resources to use a minimum TLS version of 1.3.  RCP |
| `CT.S3.PV.4` | Require that the organization's Amazon S3 resources are accessible only by IAM principals that belong to the organization or by an AWS service |
| `CT.S3.PV.5` | Require encryption of data in transit for calls to Amazon S3 resources |
| `CT.S3.PV.6` | Require all object uploads to Amazon S3 buckets to use server-side encryption with an AWS KMS key (SSE-KMS) |

**SQS — Q-*** (3)

| Control | Requires |
| --- | --- |
| `CT.SQS.PR.1` | Require any Amazon SQS queue to have a dead-letter queue configured |
| `CT.SQS.PR.2` | Require any Amazon SQS queue to have encryption at rest configured |
| `CT.SQS.PV.1` | Require that the organization's Amazon SQS resources are accessible only by IAM principals that belong to the organization, or by an AWS service |

**Step Functions — workflow process manager** (2)

| Control | Requires |
| --- | --- |
| `CT.STEPFUNCTIONS.PR.1` | Require an AWS Step Functions state machine to have logging activated |
| `CT.STEPFUNCTIONS.PR.2` | Require an AWS Step Functions state machine to have AWS X-Ray tracing activated |

**KMS — class-specific keys and envelopes** (10)

| Control | Requires |
| --- | --- |
| `CT.KMS.PR.1` | Require any AWS KMS key to have rotation configured |
| `CT.KMS.PR.2` | Require that an AWS Key Management Service asymmetric key with RSA key material used for encryption has a key length greater than 2048 bits |
| `CT.KMS.PR.3` | Require an AWS Key Management Service key policy to have a statement that limits creation of AWS KMS grants to AWS services |
| `CT.KMS.PV.1` | Require an AWS KMS key policy to have a statement that limits creation of AWS KMS grants to AWS services |
| `CT.KMS.PV.2` | Require that an AWS KMS asymmetric key with RSA key material used for encryption does not have a key length of 2048 bits |
| `CT.KMS.PV.3` | Require that an AWS KMS key is configured with the bypass policy lockout safety check enabled |
| `CT.KMS.PV.4` | Require that an AWS KMS customer-managed key (CMK) is configured with key material originating from AWS CloudHSM |
| `CT.KMS.PV.5` | Require that an AWS KMS customer-managed key (CMK) is configured with imported key material |
| `CT.KMS.PV.6` | Require that an AWS KMS customer-managed key (CMK) is configured with key material originating from an external key store (XKS) |
| `CT.KMS.PV.7` | Require that the organization's AWS Key Management Service resources are accessible only by IAM principals that belong to the organization, or by an AWS service |

**IAM — roles and permission boundaries** (6)

| Control | Requires |
| --- | --- |
| `CT.IAM.PR.1` | Require that an AWS Identity and Access Management (IAM) inline policy does not have a statement that includes "*" in the Action and Resource elements |
| `CT.IAM.PR.2` | Require that AWS Identity and Access Management (IAM) customer-managed policies do not contain a statement that includes "*" in the Action and Resource elements |
| `CT.IAM.PR.3` | Require that AWS Identity and Access Management (IAM) customer-managed policies do not have wildcard service actions |
| `CT.IAM.PR.4` | Require that an AWS Identity and Access Management(IAM) user does not have an inline or managed policy attached |
| `CT.IAM.PR.5` | Require that AWS Identity and Access Management (IAM) inline policies do not have wildcard service actions |
| `CT.IAM.PV.1` | Disallow modification of an AWS IAM role that  utilizes to manage AWS Backup resources |

**CloudTrail — audit** (4)

| Control | Requires |
| --- | --- |
| `CT.CLOUDTRAIL.PR.1` | Require an AWS CloudTrail trail to have encryption at rest activated |
| `CT.CLOUDTRAIL.PR.2` | Require an AWS CloudTrail trail to have log file validation activated |
| `CT.CLOUDTRAIL.PR.3` | Require an AWS CloudTrail trail to have an Amazon CloudWatch Logs log group configuration |
| `CT.CLOUDTRAIL.PR.4` | Require an AWS CloudTrail Lake event data store to enable encryption at rest with an AWS KMS key |

**CloudWatch — logs, metrics and alarms** (4)

| Control | Requires |
| --- | --- |
| `CT.CLOUDWATCH.PR.1` | Require an Amazon CloudWatch alarm to have an action configured for the alarm state |
| `CT.CLOUDWATCH.PR.2` | Require an Amazon CloudWatch log group to be retained for at least one year |
| `CT.CLOUDWATCH.PR.3` | Require an Amazon CloudWatch log group to be encrypted at rest with an AWS KMS key |
| `CT.CLOUDWATCH.PR.4` | Require an Amazon CloudWatch alarm to have actions activated |

**GuardDuty — object validation chain** (1)

| Control | Requires |
| --- | --- |
| `CT.GUARDDUTY.PR.1` | Require an Amazon GuardDuty detector to have Amazon S3 protection activated |

**AWS Backup — ORG-11 vault and copies** (3)

| Control | Requires |
| --- | --- |
| `CT.BACKUP.PV.1` | Disallow modification of a tag that  applies to AWS Backup resources |
| `CT.BACKUP.PV.2` | Disallow modification of an AWS Backup report plan that  manages |
| `CT.BACKUP.PV.3` | Disallow modification of an AWS Backup resource that  manages |

**ECR — only if the browser adapter is built** (3)

| Control | Requires |
| --- | --- |
| `CT.ECR.PR.1` | Require Amazon ECR repositories to have a lifecycle policy configured |
| `CT.ECR.PR.2` | Require Amazon ECR private repositories to have image scanning enabled |
| `CT.ECR.PR.3` | Require Amazon ECR private repositories to have tag immutability enabled |

## Known conflicts with this platform's own rules

These are real disagreements, not oversights. Each needs an ADR that either
adopts the control and changes our rule, or records the control as one this
landing zone will not enable and says why. Deciding it at deployment time,
silently, is the outcome to avoid.

| Control | What it requires | What this platform says | Resolution needed |
| --- | --- | --- | --- |
| `CT.APIGATEWAY.PR.2` | X-Ray tracing on a REST API stage | `tools/archcheck` bans the X-Ray SDK outright; tracing is OTLP to a collector (NFR-OBS-002) | Distinguish infrastructure-level X-Ray from an application SDK dependency, or record the control as not enabled with the OTLP path as the compensating evidence |
| `CT.LAMBDA.PR.3` | Every Lambda inside a customer-managed VPC | The serverless baseline avoids VPC attachment unless a private dependency requires it; a NAT gateway is a conditional cost item (NFR-CST-002) | An ADR that names which functions are VPC-attached and why, and what the control does to the rest |
| `CT.CLOUDWATCH.PR.2` | Log group retention of at least one year | Retention is explicit per environment and per class (NFR-OBS-004); a year is not automatically the right number for every group | Decide retention per log class first, then see whether the control's floor conflicts with any of them |
| `CT.S3.PR.9` | S3 Object Lock activated | Object Lock is required for the Recovery Safety Evidence lane (ORG-11, S3-02) but is wrong for quarantine and rendition prefixes, where lifecycle deletion is the point | Scope the control to the buckets that should have it, rather than accepting or rejecting it globally |
| `CT.APIGATEWAY.PR.3` | Encryption at rest for REST API stage cache data | The design does not use API Gateway caching; a tenant-shared cache is an isolation question before it is an encryption one | Confirm caching stays off, and record that as the reason the control is trivially satisfied rather than as an oversight |

The pattern behind all five: a control encodes a good default for a general
estate, and this platform has a specific reason for a different choice. The
work is not to argue with the control but to write the reason down where the
next person finds it.

## Controls that confirm decisions already made

Several controls are worth citing as evidence rather than debating, because
the platform already committed to them independently. Naming them in a
review turns a claim into a check somebody else's tooling performs:

| Control | Confirms |
| --- | --- |
| `CT.DYNAMODB.PR.1` | Point-in-time recovery, which the recovery tiers (NFR-REC-001..005) already require |
| `CT.DYNAMODB.PR.2` | Encryption at rest with a customer-managed key (NFR-SEC-004) |
| `CT.KMS.PR.1` | Key rotation, which ADR-0016 sets at 90 days for credential-class keys |
| `CT.SQS.PR.1` | A dead-letter queue on every queue, which the event-delivery design requires anyway |
| `CT.SQS.PR.2` | Queue encryption at rest (NFR-SEC-004) |
| `CT.CLOUDTRAIL.PR.2` | Log file validation, which auditability (NFR-SEC-012) depends on |
| `CT.IAM.PR.1` and `CT.IAM.PR.5` | No `"*"` action and resource in an inline policy — least privilege, provable (P-19, NFR-SEC-003) |
| `CT.LAMBDA.PR.2` | Function policies that prohibit public access |
| `CT.S3.PR.1` and `CT.S3.PR.12` | Block public access on buckets and access points |
| `CT.S3.PV.5`, `CT.S3.PV.3` | Encryption in transit and a TLS floor for S3 calls (NFR-SEC-005) |
| `CT.GUARDDUTY.PR.1` | GuardDuty S3 protection, which the untrusted-object validation chain depends on |

## How to use this in a review

1. Identify which BOM components the design touches.
2. Read that group's controls above and ask, for each: **would this design
   pass it as written?**
3. For a `FAIL`, decide which of three things is true — the design is wrong
   and should change; the control is wrong for us and needs an ADR; or the
   control applies to a resource this design does not create.
4. Record the answer against the finding. "We will check with the platform
   team" is not one of the three.

The one thing worth doing early rather than at G1: a design that assumes a
resource shape a proactive control forbids has to be redesigned, not
patched, because the resource never gets created in the first place.
