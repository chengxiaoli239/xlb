<?php

namespace App\Payments;

use RuntimeException;

/**
 * Resolves the configured payment provider.
 *
 * Contract:
 *  - 'sandbox' resolves the existing offline signed-sandbox provider (default).
 *  - 'crossallpay' resolves only when a complete credential set is present.
 *  - Any unknown provider or incomplete credentials fail closed; the factory
 *    never falls back to the sandbox and never enables a real provider on
 *    partial credentials.
 *
 * This class deliberately does not implement the CrossAllPay HTTP transport.
 * Real provider wiring (signing, amount/merchant checks, callback verification)
 * remains a separate, reviewable change that must be done once the merchant
 * sandbox credentials and callback contract are actually available.
 */
final class PaymentProviderFactory
{
    public const PROVIDER_SANDBOX = 'sandbox';

    public const PROVIDER_CROSSALLPAY = 'crossallpay';

    /**
     * @param  array{provider?: string|null, crossallpay?: array<string, mixed>}  $config
     */
    public function __construct(private readonly array $config) {}

    public function make(PersistentPaymentEventLedger $ledger): PaymentProvider
    {
        $provider = $this->config['provider'] ?? null;

        if ($provider === null || $provider === '') {
            throw new RuntimeException('Payment provider is not configured.');
        }

        return match ($provider) {
            self::PROVIDER_SANDBOX => new PersistentSandboxPaymentProvider(
                $this->requireSigningKey(),
                $ledger,
            ),
            self::PROVIDER_CROSSALLPAY => $this->makeCrossAllPay(),
            default => throw new RuntimeException('Unsupported payment provider: '.$provider),
        };
    }

    private function requireSigningKey(): string
    {
        $key = $this->config['app_key'] ?? null;
        if (! is_string($key) || strlen($key) < 32) {
            throw new RuntimeException('Sandbox signing key must contain at least 32 bytes.');
        }

        return $key;
    }

    private function makeCrossAllPay(): PaymentProvider
    {
        $credentials = $this->config['crossallpay'] ?? [];
        if (! is_array($credentials)) {
            throw new RuntimeException('CrossAllPay credentials are incomplete.');
        }

        foreach (['mch_id', 'key', 'reserve', 'api_base'] as $field) {
            $value = $credentials[$field] ?? null;
            if (! is_string($value) || trim($value) === '') {
                throw new RuntimeException('CrossAllPay credentials are incomplete.');
            }
        }

        // Credentials present but the real transport is intentionally not
        // implemented offline. Fail closed instead of shipping unverified code.
        throw new RuntimeException('CrossAllPay provider is not available in this build.');
    }
}
