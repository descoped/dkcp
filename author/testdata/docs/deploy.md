# Deployment

parcel-api runs as a container on the company's Kubernetes clusters. There are two environments, `staging` and
`production`, each in its own cluster and its own cloud account.

## Pipeline

Every merge to `main` starts the pipeline. It has four stages:

1. **Build.** The image is built from the `Dockerfile` at the repository root and tagged with the commit hash.
2. **Test.** Unit tests and the contract tests against the carrier simulators run in the built image.
3. **Staging.** The image is rolled out to `staging` with a rolling update. Smoke tests run against it for ten
   minutes.
4. **Production.** A maintainer approves the stage by hand. The rollout is a canary: 5% of the traffic for
   fifteen minutes, then 50%, then all of it.

A stage that fails stops the pipeline. Nothing is rolled back automatically in `staging`. In `production` the canary
is rolled back when the error rate of the new version is more than twice that of the old one.

## Configuration

Configuration is read from environment variables. The values for each environment are in `deploy/staging.env` and
`deploy/production.env`. Secrets are not in the repository: they come from the cluster's secret store and are
mounted as files under `/var/run/secrets/parcel-api/`.

The database schema is migrated by a job that runs before the rollout. A migration must work with both the old and
the new version of the service, because both run during a rolling update. A change that cannot meet this is split
into two releases.

## Rollback

A rollback is a rollout of the previous image. The command is `just rollback <environment>`, which needs the
`deployer` role. A migration is not rolled back; the previous image must work with the new schema, which the rule
above guarantees.

## Who to ask

The platform team owns the clusters and the pipeline. The parcel team owns the service and its configuration.
Outages are handled by the on-call engineer of the parcel team, who can page the platform team.
