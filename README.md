# Tools

## ECS Deployer

### Overview
Tool for controlling ECS and EC2 resources. It allows:
- Tag docker images in ECR
- Releasing microservices: update ECS services to use new versions of images
- Trigger start/stop of ec2 instances. It's supposed to be run by any scheduler

### ECS
#### ECS Deployment Types

Deployer supports four deployment types:
1. Service
2. Task which is triggered by Lambda
3. Task which is triggered by CW Event
4. Fabric chaincodes

In case of 2 and 3 Deployer only creates a new revision of task definition. Because both Lambda and
CW Event are configured to trigger the last revision.

### External Config
#### AWS S3
Need to define env variables:
- CONFIG_S3_PATH = "{bucket_name}/{key_prefix}" (starts without /)
- CONFIG_S3_REGION = "{aws_region}"

#### AWS AppConfig
This module always retrieve the last hosted version of configuration profile.

Need to define env variables:
- CONFIG_APPCONF_KEY = "{application_id}:{configuration_profile_id}"
- CONFIG_APPCONF_REGION = "{aws_region}"

### Local file
Need to define env variable:
- CONFIG_FS_PATH = "/local/path/deployer.yaml"

### Config Override
The following environment variables allow overriding of "ECS" section in loaded config
- ECS_TARGETS - list of targets separated by semicolon. Example: `ecos-qa;ecos-rc;ecos-omw`
- ECS_SERVICES - list of `service-name:tag` pairs separated by semicolon. Example: `phone:v1.2;email:v1.10`
- ECS_CHAINCODES list of `chain-name:version[:deployTag]` values separated by semicolon. DeployTag is optional. Example: `kyc:v1.1.5:v1.1.5.2`

**Note**: Semicolon `;` separator must be used without whitespace character.

## Fleet
### Overview
Tool for easy management of dynamic "dev envs". Should be used by developers and infrastructure administrators.
### Logging
The following environment variables can be used for configuration of logger
- LOG_LEVEL - allowed values: "debug" (default), "info", "warn", "error"
- LOG_STRUCTURED - set "true", if you want to enable structured logging. By default, structured logging is disabled

---------------------------------

## How to build

Using `task` command requires you to have task installed

You can check installation details on https://taskfile.dev/#/installation

For specific tasks' dependencies check their summaries
You can list task descriptions with
```bash
task
```
To see more info about specific tasks you can use
```bash
task --summary <task>
```
