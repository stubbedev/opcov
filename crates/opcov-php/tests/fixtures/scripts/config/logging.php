<?php

use App\Logging\AuditLogger;

return [
    'channels' => [
        'audit' => [
            'driver' => 'custom',
            'via' => AuditLogger::class,
        ],
    ],
];
