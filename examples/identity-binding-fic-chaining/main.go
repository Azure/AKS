// Copyright (c) Microsoft Corporation. All rights reserved.
// Licensed under the MIT license.

package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/Azure/azure-sdk-for-go/sdk/security/keyvault/azsecrets"
)

// Azure public-cloud audience; sovereign clouds require a different token-exchange audience.
const tokenExchangeAudience = "api://AzureADTokenExchange"

func newChainedCredential(tenantID, applicationClientID string) (azcore.TokenCredential, error) {
	source, err := azidentity.NewWorkloadIdentityCredential(&azidentity.WorkloadIdentityCredentialOptions{
		EnableAzureProxy: true,
	})
	if err != nil {
		return nil, fmt.Errorf("create source workload identity credential: %w", err)
	}

	getAssertion := func(ctx context.Context) (string, error) {
		token, err := source.GetToken(ctx, policy.TokenRequestOptions{
			Scopes: []string{tokenExchangeAudience + "/.default"},
		})
		if err != nil {
			return "", fmt.Errorf("acquire source managed identity token through identity binding: %w", err)
		}
		log.Print("Acquired source managed identity token for exchange")
		return token.Token, nil
	}

	// Only the first hop uses the AKS proxy. The second hop goes directly to Entra.
	return azidentity.NewClientAssertionCredential(tenantID, applicationClientID, getAssertion, nil)
}

func run(ctx context.Context) error {
	// Without the proxy environment setting, EnableAzureProxy can fall back to Entra directly.
	// Fail early so missing pod configuration doesn't surface as a confusing federation error.
	required := []string{
		"AZURE_CLIENT_ID",
		"AZURE_TENANT_ID",
		"AZURE_FEDERATED_TOKEN_FILE",
		"AZURE_KUBERNETES_TOKEN_PROXY",
		"APPLICATION_CLIENT_ID",
		"KEYVAULT_URL",
		"SECRET_NAME",
	}
	for _, name := range required {
		if os.Getenv(name) == "" {
			return fmt.Errorf("%s must be set; run the sample in a pod configured for identity binding", name)
		}
	}
	if os.Getenv("AZURE_CLIENT_ID") == os.Getenv("APPLICATION_CLIENT_ID") {
		return errors.New("AZURE_CLIENT_ID and APPLICATION_CLIENT_ID must identify different identities")
	}

	credential, err := newChainedCredential(os.Getenv("AZURE_TENANT_ID"), os.Getenv("APPLICATION_CLIENT_ID"))
	if err != nil {
		return err
	}
	client, err := azsecrets.NewClient(os.Getenv("KEYVAULT_URL"), credential, nil)
	if err != nil {
		return fmt.Errorf("create Key Vault client: %w", err)
	}

	secret, err := client.GetSecret(ctx, os.Getenv("SECRET_NAME"), "", nil)
	if err != nil {
		return fmt.Errorf("read Key Vault secret as target application: %w", err)
	}
	if secret.Value == nil {
		return errors.New("Key Vault returned no secret value")
	}
	log.Print("Successfully read Key Vault secret as target application; secret value omitted")
	return nil
}

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}
