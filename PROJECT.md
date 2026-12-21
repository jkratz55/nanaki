# Nanaki

Nanaki is intended to be a self-service Redis/DragonflyDB portal for hosting and managing Redis/DragonflyDB instances. The intent behind this project is that it will be hosted by a Platform Engineering (or DevOps team) to allow product teams and development teams to provision and manage their own Redis/DragonflyDB instances.

In order to achieve this Nanaki will have three components:

1. Controller - Handles reconciling a new customer RedisInstance resource creating the necessary StatefulSet, Service, PodDisruptionBudget, Create/Rotating Secrets, Certs, etc. This will run on each target K8s cluster.
2. Agent - Runs on every K8s cluster and maintains a long-lived gRPC connection with the Portal. On connect it sends a full snapshot of every RedisInstance status, and anytime something changes, sends those updates to the Portal. It also handle events like restarting Redis and carrying out local commands. It also needs to support diagnostics such as INTO, SLOWLOG, LATENCY, MEMORY STATS, etc.
3. Portal (API and UI) - Web Application / Portal that displays all the Redis and DragonflyDB instances, and stores the known state in PostgreSQL. The portal supports requesting provisioning of new Redis/Dragonfly, upgrading version, restarting, etc.

Below is a potential architecture

![img.png](img.png)

Research needs to be done to understand what is the best path for storing the desired state. We already use ArgoCD and Gitops, so using Git is an option. We would get rollbacks and version control for free. But in that case, the Portal will effectively be performing commits and raising/merging PRs against a Git repository. Another option would be to store the state in PostgreSQL. However, I'm not sure of that is a good idea in the event the database is corrupted or lost.

There will also be a difference between how Redis and DragonflyDB are implemented. We already have the Dragonfly Operator deployed and using it to provision and manage DragonflyDB. DragonflyDB already has their own official CRDs we are already using, so I wouldn't want to try to build anything on top of those. Nanaki just needs to work with the existing DragonflyDB Operator and instances. For Redis, we don't use OSS Redis Cluster. We only run Redis using using Sentinel with the DandyDev Redis HA Helm Chart. If it makes sense, the Controller can use that Helm chart to render the manifests but I don't know how feasible that is. But we need the functionality of the DandyDev Redis HA Helm Chart. We need to be able to route to the master on port 6379, and load balance between the replicas on port 6380. We need to be able to configure Redis with custom config, resource etc.

## Portal Requirements

### Provisioning Redis

When a user goes to provision a Redis in the portal they should be able to set the following options.

* Version (dropdown driven by config in DB)
* Environment (dropdown driven by config in DB)
* Memory
* Replicas
* Team
* Cost Center

### Managing Redis

From the portal dev teams should have the following capabilities:

1. Restart Redis
2. Flush DB
3. Diagnose Issues
4. Upgrade Redis Version
5. View Status, Metrics, etc
6. Delete Redis

### Provisioning DragonflyDB

* Version (dropdown driven by config in DB)
* Environment (dropdown driven by config in DB)
* Memory
* Shards
* Replicas
* Team
* Cost Center
* Snapshot cron schedule (empty means off)
* Tiering
* TLS Toggle

### Managing DragonflyDB

1. Restart DragonflyDB
2. Flush DB
3. Diagnose Issues
4. Upgrade Redis Version
5. View Status, Metrics, etc
6. Delete DragonflyDB

### Style Guide and Technical Guide

1. Must use React with TypeScript
2. Must use Vite
3. Must be modern and comfortable UI using MUI theming and design
4. Backend API and server must be written in Go using the latest version of Echo: https://echo.labstack.com/
5. Types and test must be grouped together. Methods of a type cannot spread among multiple files and all tests must follow the convention of being under the same name as the code being tested. IE, all code being tested from controller.go must be under controller_test.go.
6. All code must be well documented and be written in a manner where it can be read and maintained by a human.