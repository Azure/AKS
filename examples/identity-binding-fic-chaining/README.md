# Chain an AKS identity binding to a Microsoft Entra application

This Go sample reads an Azure Key Vault secret as a Microsoft Entra application, using a user-assigned managed identity (UAMI) as a federated credential. The pod authenticates as the source UAMI through Azure Kubernetes Service (AKS) identity binding.

The token chain uses the source UAMI as a credential for the target application:

```mermaid
flowchart TD
    SA["Pod-bound ServiceAccount token"]
    IB["AKS identity binding"]
    SourceEntra["Microsoft Entra token exchange<br/>Source UAMI identity binding FIC"]
    UAMI["Source UAMI access token<br/>Audience: api://AzureADTokenExchange"]
    Entra["Microsoft Entra token exchange<br/>Target app FIC trusts the source UAMI"]
    App["Target application access token<br/>Audience: Key Vault"]
    KV["Key Vault"]
    SA --> IB --> SourceEntra --> UAMI --> Entra --> App --> KV
```

The application in the pod performs both exchanges. Only the first uses the identity binding proxy:

```mermaid
sequenceDiagram
    autonumber
    participant Pod as Application in AKS pod
    participant IB as AKS identity binding
    participant Entra as Microsoft Entra
    participant KV as Key Vault
    Note over Pod: Key Vault client requests a token from the target credential
    Note over Pod: Target credential calls the source credential through its assertion callback
    Pod->>IB: Pod-bound ServiceAccount token + source UAMI client ID<br/>Scope: api://AzureADTokenExchange/.default
    IB->>IB: Validate the pod token and authorization to use the source UAMI
    IB->>Entra: Forward source UAMI token request
    Entra->>Entra: Validate the source UAMI's identity binding FIC
    Entra-->>IB: Source UAMI access token<br/>Audience: api://AzureADTokenExchange
    IB-->>Pod: Source UAMI access token
    Pod->>Entra: Source UAMI token as client assertion + target app client ID<br/>Scope: https://vault.azure.net/.default
    Entra->>Entra: Validate the target app FIC that trusts the source UAMI
    Entra-->>Pod: Target application access token for Key Vault
    Pod->>KV: Read secret using the target application token
    KV->>KV: Check the target service principal's resource permissions
    KV-->>Pod: Secret
```

The sample uses two different client IDs. `AZURE_CLIENT_ID` identifies the source UAMI; `APPLICATION_CLIENT_ID` identifies the target app. It doesn't create an application secret or print tokens or secret values.

This sample targets Azure public cloud with the source UAMI and app registration in the same tenant.

## Prerequisites

- An AKS cluster with workload identity and an OIDC issuer enabled. Identity bindings don't yet support clusters with API server VNet integration. Follow [Set up identity bindings](https://learn.microsoft.com/azure/aks/identity-bindings) for prerequisites and permissions.
- Azure CLI 2.73.0 or later with the `az aks identity-binding` commands, `kubectl`, Docker with Buildx, and `envsubst`. Go 1.27 or later is needed only for a local build. The container build uses Go 1.27.5.
- Permission to create a UAMI and identity binding, configure Kubernetes RBAC, create an Entra app and its federated credential, and assign Azure roles.
- An Azure container registry that your AKS cluster can pull from.
- An Azure RBAC-enabled Key Vault containing a test secret. Use a dedicated test vault.
- Network access from the pod to the AKS identity binding proxy, Microsoft Entra token endpoint, and Key Vault. The second exchange goes directly to Entra.

## Set resource names

Use your own subscription and existing test resources. The following commands assume the cluster, registry, vault, and source identity use the same resource group.

```bash
az account set --subscription "<subscription-id>"

export RESOURCE_GROUP="<resource-group>"
export CLUSTER_NAME="<aks-cluster>"
export ACR_NAME="<container-registry>"
export KEYVAULT_NAME="<key-vault>"
export SECRET_NAME="<test-secret-name>"
export SOURCE_IDENTITY_NAME="fic-chaining-source"
export TENANT_ID=$(az account show --query tenantId -o tsv)
export KEYVAULT_URL=$(az keyvault show --name "$KEYVAULT_NAME" --query properties.vaultUri -o tsv)
```

## Configure the source identity

Create a UAMI and bind it to the cluster. The Kubernetes permissions are configured by `job.yaml` later.

```bash
az identity create --resource-group "$RESOURCE_GROUP" --name "$SOURCE_IDENTITY_NAME"

export SOURCE_RESOURCE_ID=$(az identity show \
  --resource-group "$RESOURCE_GROUP" --name "$SOURCE_IDENTITY_NAME" --query id -o tsv)
export SOURCE_CLIENT_ID=$(az identity show \
  --resource-group "$RESOURCE_GROUP" --name "$SOURCE_IDENTITY_NAME" --query clientId -o tsv)
export SOURCE_PRINCIPAL_ID=$(az identity show \
  --resource-group "$RESOURCE_GROUP" --name "$SOURCE_IDENTITY_NAME" --query principalId -o tsv)

az aks identity-binding create \
  --resource-group "$RESOURCE_GROUP" \
  --cluster-name "$CLUSTER_NAME" \
  --name fic-chaining-source \
  --managed-identity-resource-id "$SOURCE_RESOURCE_ID"
```

Don't grant the source UAMI access to the test vault. Only the target application's service principal needs that permission.

## Configure the target application

Create a single-tenant app and its service principal.

```bash
export APPLICATION_CLIENT_ID=$(az ad app create \
  --display-name "aks-fic-chaining-sample" \
  --sign-in-audience AzureADMyOrg --query appId -o tsv)
export APPLICATION_OBJECT_ID=$(az ad app show \
  --id "$APPLICATION_CLIENT_ID" --query id -o tsv)
export APPLICATION_PRINCIPAL_ID=$(az ad sp create \
  --id "$APPLICATION_CLIENT_ID" --query id -o tsv)
```

Create a federated identity credential on the app. Its subject is the source UAMI's **principal ID**, not its client ID or the Kubernetes ServiceAccount name.

```bash
cat > federated-credential.json <<EOF
{
  "name": "trust-ib-source",
  "issuer": "https://login.microsoftonline.com/${TENANT_ID}/v2.0",
  "subject": "${SOURCE_PRINCIPAL_ID}",
  "audiences": ["api://AzureADTokenExchange"]
}
EOF

az ad app federated-credential create \
  --id "$APPLICATION_OBJECT_ID" \
  --parameters federated-credential.json

export KEYVAULT_RESOURCE_ID=$(az keyvault show \
  --name "$KEYVAULT_NAME" --query id -o tsv)

export KEYVAULT_ROLE_ASSIGNMENT_ID=$(az role assignment create \
  --assignee-object-id "$APPLICATION_PRINCIPAL_ID" \
  --assignee-principal-type ServicePrincipal \
  --role "Key Vault Secrets User" \
  --scope "$KEYVAULT_RESOURCE_ID" --query id -o tsv)
```

The app registration's object ID and the service principal's object ID aren't interchangeable. Use the app registration for the federated credential and the service principal for Azure RBAC.

For portal instructions, restrictions, and other cloud audiences, see [Configure an application to trust a managed identity](https://learn.microsoft.com/entra/workload-id/workload-identity-federation-config-app-trust-managed-identity). This sample's code and configuration use the public-cloud audience.

## Build and run

Build from this folder. Use a versioned image tag. The build cross-compiles on the build host and publishes Linux images for both AMD64 and Arm64 nodes.

If Docker reports that multi-platform builds aren't supported by the `docker` driver, run `docker buildx create --driver docker-container --use` and retry the build.

```bash
export REGISTRY_SERVER=$(az acr show --name "$ACR_NAME" --query loginServer -o tsv)
export SAMPLE_IMAGE="${REGISTRY_SERVER}/fic-chaining:v1"

az acr login --name "$ACR_NAME"
docker buildx build --platform linux/amd64,linux/arm64 --tag "$SAMPLE_IMAGE" --push .

# Skip this command if the cluster already has permission to pull from the registry.
az aks update --resource-group "$RESOURCE_GROUP" --name "$CLUSTER_NAME" --attach-acr "$ACR_NAME"

# Use a separate kubeconfig so the sample doesn't change your current context.
az aks get-credentials --resource-group "$RESOURCE_GROUP" \
  --name "$CLUSTER_NAME" --file ./kubeconfig
export KUBECONFIG="$PWD/kubeconfig"

# Wait for the webhook deployment to finish rolling out before creating the Job.
# The webhook injects the projected token and identity binding settings at pod creation.
kubectl rollout status deployment/azure-wi-webhook-controller-manager \
  --namespace kube-system --timeout=180s

envsubst '${SOURCE_CLIENT_ID} ${TENANT_ID} ${APPLICATION_CLIENT_ID} ${KEYVAULT_URL} ${SECRET_NAME} ${SAMPLE_IMAGE}' \
  < job.yaml > job.rendered.yaml

kubectl apply --dry-run=client -f job.rendered.yaml
kubectl apply -f job.rendered.yaml
kubectl wait --for=condition=complete job/fic-chaining \
  --namespace fic-chaining --timeout=180s
kubectl logs --namespace fic-chaining job/fic-chaining
```

Expected log messages:

```text
Acquired source managed identity token for exchange
Successfully read Key Vault secret as target application; secret value omitted
```

The program exits successfully after one read. Because the source UAMI has no vault permission, a successful read verifies the target application's access rather than direct access as the source UAMI.

For local compilation checks:

```bash
go test ./...
go vet ./...
go build -o fic-chaining .
```

Running the binary outside an appropriately configured AKS pod doesn't validate identity binding.

## Security considerations

The target app trusts the source UAMI, not an application namespace's ServiceAccount. Every workload authorized to use that source UAMI can potentially authenticate as each app that trusts it. Use separate source identities for different trust boundaries, restrict Kubernetes RBAC and workload configuration, and grant the target app only the resource permissions it needs.

This is not on-behalf-of authorization: it doesn't require a second workload's token or preserve that workload's identity in the final authorization decision. Identity binding still requires the source pod's bound ServiceAccount token.

Your application must explicitly implement both credential steps and configure both identities. Enabling identity binding in the SDK (`EnableAzureProxy`) or adding the pod annotation doesn't add chaining by itself.

## Troubleshoot

| Symptom | Check |
| --- | --- |
| Missing `AZURE_KUBERNETES_TOKEN_PROXY` or token file | Confirm the pod uses the annotated ServiceAccount, has the workload identity label and identity binding annotation, and was created after the updated webhook became ready. |
| Source token request is forbidden | Check the binding and the `use-managed-identity` ClusterRoleBinding for the sample ServiceAccount. |
| Entra reports no matching federated credential | Check the target app's credential: source UAMI principal ID, tenant-specific issuer ending in `/v2.0`, and audience `api://AzureADTokenExchange`. Allow time for propagation. |
| Key Vault returns 403 | Assign `Key Vault Secrets User` to the target **service principal**, not the app registration object or source UAMI. Check vault network rules and allow time for role propagation. |
| Job fails | Run `kubectl logs -n fic-chaining job/fic-chaining` and `kubectl describe pods -n fic-chaining`. Delete only the sample Job before rerunning it after a fix. |

Don't print access tokens, projected tokens, or secret values while troubleshooting.

## Clean up

Remove only the sample's Kubernetes resources. If you rerun the sample, delete just the Job and reapply the rendered manifest.

```bash
kubectl delete -f job.rendered.yaml
```

If you created the source identity, binding, app, and role assignment only for this sample, also remove them:

```bash
az role assignment delete --ids "$KEYVAULT_ROLE_ASSIGNMENT_ID"

az ad app delete --id "$APPLICATION_OBJECT_ID"
az aks identity-binding delete --resource-group "$RESOURCE_GROUP" \
  --cluster-name "$CLUSTER_NAME" --name fic-chaining-source
az identity delete --resource-group "$RESOURCE_GROUP" --name "$SOURCE_IDENTITY_NAME"
```

Deleting the source UAMI also removes its identity-binding FIC. Don't delete a shared identity, cluster, vault, registry, or resource group.
