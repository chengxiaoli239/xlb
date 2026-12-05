<?php

namespace Tests\Unit;

use App\Services\DisabledNodePeerProvisioningDriver;
use App\Services\DisabledNodePeerRevocationDriver;
use App\Services\DisabledNodePeerSubscriptionBindingDriver;
use App\Services\DisabledNodePeerUsageDriver;
use App\Services\HttpNodePeerProvisioningDriver;
use App\Services\HttpNodePeerRevocationDriver;
use App\Services\HttpNodePeerSubscriptionBindingDriver;
use App\Services\HttpNodePeerUsageDriver;
use App\Services\NodePeerProvisioningDriver;
use App\Services\NodePeerRevocationDriver;
use App\Services\NodePeerSubscriptionBindingDriver;
use App\Services\NodePeerUsageDriver;
use App\Services\SandboxNodePeerProvisioningDriver;
use App\Services\SandboxNodePeerRevocationDriver;
use App\Services\SandboxNodePeerSubscriptionBindingDriver;
use Tests\TestCase;

/**
 * Locks the fail-closed driver selection in AppServiceProvider: without an explicitly
 * configured agent driver + per-operation enable flag, the container must resolve to a
 * Disabled* driver so no real node mutation can happen when external node assets are absent.
 */
final class NodeDriverFailClosedBindingTest extends TestCase
{
    private function closeAllGates(): void
    {
        config([
            'node_access.driver' => 'disabled',
            'node_access.enabled' => false,
            'node_access.provisioning_enabled' => false,
            'node_access.subscription_binding_enabled' => false,
            'node_access.usage_reconciliation_enabled' => false,
        ]);
    }

    public function test_default_config_resolves_every_driver_to_disabled(): void
    {
        $this->closeAllGates();

        $this->assertInstanceOf(DisabledNodePeerRevocationDriver::class, $this->app->make(NodePeerRevocationDriver::class));
        $this->assertInstanceOf(DisabledNodePeerProvisioningDriver::class, $this->app->make(NodePeerProvisioningDriver::class));
        $this->assertInstanceOf(DisabledNodePeerSubscriptionBindingDriver::class, $this->app->make(NodePeerSubscriptionBindingDriver::class));
        $this->assertInstanceOf(DisabledNodePeerUsageDriver::class, $this->app->make(NodePeerUsageDriver::class));
    }

    public function test_unknown_driver_fails_closed_even_with_every_gate_enabled(): void
    {
        config([
            'node_access.driver' => 'not-a-real-driver',
            'node_access.enabled' => true,
            'node_access.provisioning_enabled' => true,
            'node_access.subscription_binding_enabled' => true,
            'node_access.usage_reconciliation_enabled' => true,
        ]);

        $this->assertInstanceOf(DisabledNodePeerRevocationDriver::class, $this->app->make(NodePeerRevocationDriver::class));
        $this->assertInstanceOf(DisabledNodePeerProvisioningDriver::class, $this->app->make(NodePeerProvisioningDriver::class));
        $this->assertInstanceOf(DisabledNodePeerSubscriptionBindingDriver::class, $this->app->make(NodePeerSubscriptionBindingDriver::class));
        $this->assertInstanceOf(DisabledNodePeerUsageDriver::class, $this->app->make(NodePeerUsageDriver::class));
    }

    public function test_agent_driver_without_enable_flags_stays_disabled(): void
    {
        config([
            'node_access.driver' => 'agent',
            'node_access.enabled' => false,
            'node_access.provisioning_enabled' => false,
            'node_access.subscription_binding_enabled' => false,
            'node_access.usage_reconciliation_enabled' => false,
        ]);

        $this->assertInstanceOf(DisabledNodePeerRevocationDriver::class, $this->app->make(NodePeerRevocationDriver::class));
        $this->assertInstanceOf(DisabledNodePeerProvisioningDriver::class, $this->app->make(NodePeerProvisioningDriver::class));
        $this->assertInstanceOf(DisabledNodePeerSubscriptionBindingDriver::class, $this->app->make(NodePeerSubscriptionBindingDriver::class));
        $this->assertInstanceOf(DisabledNodePeerUsageDriver::class, $this->app->make(NodePeerUsageDriver::class));
    }

    public function test_each_enabled_flag_only_opens_its_own_http_driver(): void
    {
        config(['node_access.driver' => 'agent']);

        // Only revocation enabled: it alone becomes HTTP, the rest stay disabled.
        config(['node_access.enabled' => true]);
        $this->assertInstanceOf(HttpNodePeerRevocationDriver::class, $this->app->make(NodePeerRevocationDriver::class));
        $this->assertInstanceOf(DisabledNodePeerProvisioningDriver::class, $this->app->make(NodePeerProvisioningDriver::class));
        $this->assertInstanceOf(DisabledNodePeerSubscriptionBindingDriver::class, $this->app->make(NodePeerSubscriptionBindingDriver::class));
        $this->assertInstanceOf(DisabledNodePeerUsageDriver::class, $this->app->make(NodePeerUsageDriver::class));

        // Now every flag on: all four resolve to their HTTP driver.
        config([
            'node_access.provisioning_enabled' => true,
            'node_access.subscription_binding_enabled' => true,
            'node_access.usage_reconciliation_enabled' => true,
        ]);
        $this->assertInstanceOf(HttpNodePeerProvisioningDriver::class, $this->app->make(NodePeerProvisioningDriver::class));
        $this->assertInstanceOf(HttpNodePeerSubscriptionBindingDriver::class, $this->app->make(NodePeerSubscriptionBindingDriver::class));
        $this->assertInstanceOf(HttpNodePeerUsageDriver::class, $this->app->make(NodePeerUsageDriver::class));
    }

    public function test_enable_flag_without_agent_driver_cannot_open_http_driver(): void
    {
        config([
            'node_access.driver' => 'disabled',
            'node_access.enabled' => true,
            'node_access.provisioning_enabled' => true,
            'node_access.subscription_binding_enabled' => true,
            'node_access.usage_reconciliation_enabled' => true,
        ]);

        $this->assertInstanceOf(DisabledNodePeerRevocationDriver::class, $this->app->make(NodePeerRevocationDriver::class));
        $this->assertInstanceOf(DisabledNodePeerProvisioningDriver::class, $this->app->make(NodePeerProvisioningDriver::class));
        $this->assertInstanceOf(DisabledNodePeerSubscriptionBindingDriver::class, $this->app->make(NodePeerSubscriptionBindingDriver::class));
        $this->assertInstanceOf(DisabledNodePeerUsageDriver::class, $this->app->make(NodePeerUsageDriver::class));
    }

    public function test_sandbox_driver_is_used_in_testing_environment(): void
    {
        config(['node_access.driver' => 'sandbox']);

        $this->assertInstanceOf(SandboxNodePeerRevocationDriver::class, $this->app->make(NodePeerRevocationDriver::class));
        $this->assertInstanceOf(SandboxNodePeerProvisioningDriver::class, $this->app->make(NodePeerProvisioningDriver::class));
        $this->assertInstanceOf(SandboxNodePeerSubscriptionBindingDriver::class, $this->app->make(NodePeerSubscriptionBindingDriver::class));
        // Usage has no sandbox driver and must stay disabled.
        $this->assertInstanceOf(DisabledNodePeerUsageDriver::class, $this->app->make(NodePeerUsageDriver::class));
    }

    public function test_sandbox_driver_is_not_used_outside_local_and_testing(): void
    {
        $this->app->detectEnvironment(fn () => 'production');
        config(['node_access.driver' => 'sandbox']);

        $this->assertInstanceOf(DisabledNodePeerRevocationDriver::class, $this->app->make(NodePeerRevocationDriver::class));
        $this->assertInstanceOf(DisabledNodePeerProvisioningDriver::class, $this->app->make(NodePeerProvisioningDriver::class));
        $this->assertInstanceOf(DisabledNodePeerSubscriptionBindingDriver::class, $this->app->make(NodePeerSubscriptionBindingDriver::class));
    }
}
