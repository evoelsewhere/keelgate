# egress-proxy-targets Specification

## Purpose

Defines which network addresses a sandbox can reach through the egress proxy, whatever its policy allows.

## Requirements

### Requirement: Git is recognised only in the shape git sends

A GitHub connection SHALL treat a request as a git fetch or push only for `GET /{owner}/{repo}/info/refs` with the query `service=git-upload-pack` or `service=git-receive-pack` alone, and for `POST /{owner}/{repo}/git-upload-pack` or `/git-receive-pack` without a query, on a host that serves git. An `apikey` connection SHALL apply the same methods and queries after any non-empty repository path. Any other request is classified by the connection's other rules, or refused.

#### Scenario: A path that only ends like git
- **WHEN** an agent sends `DELETE` to a GitHub path that ends in `/git-upload-pack`
- **THEN** it is not authorized as a contents read

### Requirement: A tunnel ends with its client

The proxy SHALL end the upstream call of an intercepted request when the client leaves, also when the upstream is silent. It MUST NOT end a call to a client that is still there because the upstream is quiet.

#### Scenario: The client leaves a silent stream
- **WHEN** an upstream has sent its headers and nothing more, and the client closes the tunnel
- **THEN** the proxy ends the upstream call

### Requirement: A brokered connection upgrades no protocol

A Kubernetes or `apikey` connection SHALL refuse any request that carries an `Upgrade` header, whatever its `Connection` headers say.

#### Scenario: Two Connection headers
- **WHEN** an agent sends a pod `exec` request with `Connection: keep-alive`, a second `Connection: Upgrade` and `Upgrade: websocket`
- **THEN** the proxy refuses it and the cluster receives nothing

### Requirement: A request is decided on the path that is forwarded

The proxy SHALL answer 400, before it classifies the request or injects a credential, to a request inside a tunnel or on a platform listener whose path is not the one its upstream would receive: an opaque request-target, a path that does not start with `/` (`*`, an authority or an empty path), a `CONNECT` inside a tunnel, or a path with a `.` or `..` segment, encoded or not. A platform listener that serves only some paths SHALL match them against the encoded path. A Kubernetes connection SHALL refuse a path with an empty segment. A request inside a tunnel goes to the `CONNECT` target, whatever host its request line or `Host` header names.

#### Scenario: A scheme written twice
- **WHEN** an agent with only `connection:prod:cluster:read` sends `GET https:https://k8s.test/api/v1/namespaces/default/secrets` inside the tunnel
- **THEN** the proxy answers 400 and the cluster receives nothing

#### Scenario: An empty segment
- **WHEN** an agent sends `GET /api/v1/namespaces//secrets` to a Kubernetes connection
- **THEN** the proxy refuses it as a request it cannot classify

### Requirement: The platform's own networks are out of reach

The proxy SHALL refuse a target chosen by a client when its address is inside a subnet of one of the proxy's own network interfaces. It MUST check the address after name resolution, for tunnels and for intercepted requests.

#### Scenario: Tunnel to the database
- **WHEN** a sandbox with the grant `egress:*:connect` opens a tunnel to the address of Postgres on the control network
- **THEN** the proxy answers 403 and opens no connection

#### Scenario: Host name that resolves to a platform network
- **WHEN** a sandbox asks for a host name whose address is on the control network
- **THEN** the proxy answers 403 and opens no connection

#### Scenario: Container of another tenant
- **WHEN** the proxy was attached to the network of tenant `acme` after it started, and a sandbox of tenant `globex` opens a tunnel to a container there
- **THEN** the proxy answers 403

#### Scenario: The interfaces cannot be read
- **WHEN** the proxy cannot read its network interfaces
- **THEN** it refuses the target

### Requirement: Self-hosted systems stay in reach

The proxy SHALL allow a private address outside its own subnets when policy allows the target.

#### Scenario: Self-hosted GitLab
- **WHEN** a sandbox with a matching grant opens a tunnel to a private address outside the proxy's subnets
- **THEN** the proxy connects
