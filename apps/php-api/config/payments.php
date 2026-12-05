<?php

return [

    /*
    |--------------------------------------------------------------------------
    | Payment Provider Selection
    |--------------------------------------------------------------------------
    |
    | provider: 'sandbox' keeps the offline signed-sandbox provider (default).
    | 'crossallpay' requires a complete credential set below; incomplete or
    | unknown configuration fails closed — it never silently falls back to
    | the sandbox and never enables real collection on partial credentials.
    |
    | Credentials are environment-only. Never commit keys or real merchant
    | identifiers to the repository or pass them through chat/documents.
    |
    */

    'provider' => env('PAY_PROVIDER', 'sandbox'),

    'crossallpay' => [
        'mch_id' => env('CROSSALLPAY_MCH_ID'),
        'key' => env('CROSSALLPAY_KEY'),
        'reserve' => env('CROSSALLPAY_RESERVE'),
        'api_base' => env('CROSSALLPAY_API_BASE', 'https://server.afkjie.com'),
    ],

];
