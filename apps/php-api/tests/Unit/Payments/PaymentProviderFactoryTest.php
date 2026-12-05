<?php

namespace Tests\Unit\Payments;

use App\Payments\PaymentProviderFactory;
use App\Payments\PersistentPaymentEventLedger;
use App\Payments\PersistentSandboxPaymentProvider;
use PHPUnit\Framework\TestCase;
use RuntimeException;

class PaymentProviderFactoryTest extends TestCase
{
    private const KEY = 'local-test-signing-key-32-bytes-minimum';

    private function ledger(): PersistentPaymentEventLedger
    {
        return new PersistentPaymentEventLedger;
    }

    public function test_default_config_resolves_sandbox_provider(): void
    {
        $provider = (new PaymentProviderFactory([
            'provider' => 'sandbox',
            'app_key' => self::KEY,
            'crossallpay' => [],
        ]))->make($this->ledger());

        $this->assertInstanceOf(PersistentSandboxPaymentProvider::class, $provider);
        $this->assertSame('signed-sandbox', $provider->providerCode());
    }

    public function test_missing_provider_fails_closed(): void
    {
        $this->expectException(RuntimeException::class);
        $this->expectExceptionMessage('not configured');

        (new PaymentProviderFactory([
            'app_key' => self::KEY,
        ]))->make($this->ledger());
    }

    public function test_unknown_provider_fails_closed_without_fallback(): void
    {
        $this->expectException(RuntimeException::class);
        $this->expectExceptionMessage('Unsupported payment provider');

        (new PaymentProviderFactory([
            'provider' => 'mystery-gateway',
            'app_key' => self::KEY,
            'crossallpay' => $this->fullCrossAllPayConfig(),
        ]))->make($this->ledger());
    }

    public function test_crossallpay_with_incomplete_credentials_fails_closed(): void
    {
        foreach (['mch_id', 'key', 'reserve', 'api_base'] as $missing) {
            $credentials = $this->fullCrossAllPayConfig();
            unset($credentials[$missing]);

            try {
                (new PaymentProviderFactory([
                    'provider' => 'crossallpay',
                    'app_key' => self::KEY,
                    'crossallpay' => $credentials,
                ]))->make($this->ledger());
                $this->fail('Expected fail-closed when '.$missing.' is missing.');
            } catch (RuntimeException $exception) {
                $this->assertStringContainsString('incomplete', $exception->getMessage());
            }
        }
    }

    public function test_crossallpay_with_blank_credential_fails_closed(): void
    {
        $credentials = $this->fullCrossAllPayConfig();
        $credentials['key'] = '   ';

        $this->expectException(RuntimeException::class);
        $this->expectExceptionMessage('incomplete');

        (new PaymentProviderFactory([
            'provider' => 'crossallpay',
            'app_key' => self::KEY,
            'crossallpay' => $credentials,
        ]))->make($this->ledger());
    }

    public function test_crossallpay_with_complete_credentials_still_fails_closed_offline(): void
    {
        $this->expectException(RuntimeException::class);
        $this->expectExceptionMessage('not available in this build');

        (new PaymentProviderFactory([
            'provider' => 'crossallpay',
            'app_key' => self::KEY,
            'crossallpay' => $this->fullCrossAllPayConfig(),
        ]))->make($this->ledger());
    }

    public function test_sandbox_with_short_signing_key_fails_closed(): void
    {
        $this->expectException(RuntimeException::class);
        $this->expectExceptionMessage('at least 32 bytes');

        (new PaymentProviderFactory([
            'provider' => 'sandbox',
            'app_key' => 'too-short',
            'crossallpay' => [],
        ]))->make($this->ledger());
    }

    /**
     * @return array{mch_id: string, key: string, reserve: string, api_base: string}
     */
    private function fullCrossAllPayConfig(): array
    {
        return [
            'mch_id' => 'fake-merchant-id-for-offline-test',
            'key' => 'fake-key-for-offline-test',
            'reserve' => 'fake-reserve-for-offline-test',
            'api_base' => 'https://server.afkjie.com',
        ];
    }
}
