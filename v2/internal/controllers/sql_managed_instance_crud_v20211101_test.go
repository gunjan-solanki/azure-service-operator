/*
Copyright (c) Microsoft Corporation.
Licensed under the MIT license.
*/

package controllers_test

import (
	"testing"

	. "github.com/onsi/gomega"

	network "github.com/Azure/azure-service-operator/v2/api/network/v1api20201101"
	sql "github.com/Azure/azure-service-operator/v2/api/sql/v20211101"
	"github.com/Azure/azure-service-operator/v2/internal/testcommon"
	"github.com/Azure/azure-service-operator/v2/internal/util/to"
	"github.com/Azure/azure-service-operator/v2/pkg/genruntime"
)

// SQL Managed Instance requires a delegated subnet (/26 minimum) and takes 30-60 minutes to provision.
func Test_SQL_ManagedInstance_CRUD(t *testing.T) {
	t.Parallel()

	tc := globalTestContext.ForTest(t)
	tc.AzureRegion = to.Ptr("westus2")

	// Create admin password secret
	secretName := "sqlmisecret"
	adminPasswordKey := "adminPassword"
	adminPasswordSecretRef := createPasswordSecret(secretName, adminPasswordKey, tc)

	rg := tc.CreateTestResourceGroupAndWait()

	// Create VNet for the MI subnet
	vnet := &network.VirtualNetwork{
		ObjectMeta: tc.MakeObjectMeta("mivnet"),
		Spec: network.VirtualNetwork_Spec{
			Owner:    testcommon.AsOwner(rg),
			Location: tc.AzureRegion,
			AddressSpace: &network.AddressSpace{
				AddressPrefixes: []string{"10.0.0.0/16"},
			},
		},
	}

	// Delegated subnet for SQL MI — /26 minimum
	subnet := &network.VirtualNetworksSubnet{
		ObjectMeta: tc.MakeObjectMeta("misubnet"),
		Spec: network.VirtualNetworksSubnet_Spec{
			Owner:         testcommon.AsOwner(vnet),
			AddressPrefix: to.Ptr("10.0.0.0/26"),
			Delegations: []network.Delegation{
				{
					Name:        to.Ptr("sqlmi-delegation"),
					ServiceName: to.Ptr("Microsoft.Sql/managedInstances"),
				},
			},
		},
	}

	tc.CreateResourcesAndWait(vnet, subnet)

	// ConfigMap destination for FQDN export
	configMap := "miconfig"
	configMapKey := "fqdn"

	// Create SQL Managed Instance — minimum spec (GP_Gen5, 4 vCores, 32 GB)
	mi := &sql.ManagedInstance{
		ObjectMeta: tc.MakeObjectMeta("sqlmi"),
		Spec: sql.ManagedInstance_Spec{
			Location:                   tc.AzureRegion,
			Owner:                      testcommon.AsOwner(rg),
			AdministratorLogin:         to.Ptr("miadmin"),
			AdministratorLoginPassword: &adminPasswordSecretRef,
			SubnetReference: tc.MakeReferenceFromResource(subnet),
			Sku: &sql.Sku{
				Name: to.Ptr("GP_Gen5"),
				Tier: to.Ptr("GeneralPurpose"),
			},
			VCores:                    to.Ptr(4),
			StorageSizeInGB:           to.Ptr(32),
			LicenseType:               to.Ptr(sql.ManagedInstanceProperties_LicenseType_LicenseIncluded),
			PublicDataEndpointEnabled: to.Ptr(false),
			OperatorSpec: &sql.ManagedInstanceOperatorSpec{
				ConfigMaps: &sql.ManagedInstanceOperatorConfigMaps{
					FullyQualifiedDomainName: &genruntime.ConfigMapDestination{
						Name: configMap,
						Key:  configMapKey,
					},
				},
			},
		},
	}

	tc.CreateResourceAndWait(mi)
	tc.Expect(mi.Status.Id).ToNot(BeNil())
	tc.Expect(mi.Status.FullyQualifiedDomainName).ToNot(BeNil())

	tc.ExpectConfigMapHasKeysAndValues(
		configMap,
		configMapKey,
		*mi.Status.FullyQualifiedDomainName)

	// Run sub-resource tests in parallel
	tc.RunParallelSubtests(
		testcommon.Subtest{
			Name: "SQL ManagedInstance Database CRUD",
			Test: func(tc *testcommon.KubePerTestContext) {
				SQL_ManagedInstance_Database_CRUD(tc, mi)
			},
		},
	)

	armId := *mi.Status.Id
	tc.DeleteResourceAndWait(mi)
	tc.ExpectResourceIsDeletedInAzure(armId, string(sql.APIVersion_Value))
}

func SQL_ManagedInstance_Database_CRUD(tc *testcommon.KubePerTestContext, mi *sql.ManagedInstance) {
	db := &sql.ManagedInstancesDatabase{
		ObjectMeta: tc.MakeObjectMeta("midb"),
		Spec: sql.ManagedInstancesDatabase_Spec{
			Owner:    testcommon.AsOwner(mi),
			Location: mi.Spec.Location,
		},
	}

	tc.CreateResourceAndWait(db)

	tc.Expect(db.Status.Id).ToNot(BeNil())
	armId := *db.Status.Id

	tc.DeleteResourceAndWait(db)
	tc.ExpectResourceIsDeletedInAzure(armId, string(sql.APIVersion_Value))
}
