<?php

use App\Logging\CreateLogger;
use App\Logging\Tapper;

return [

    'default' => env('LOG_CHANNEL', 'daily'),

    'channels' => [
        'daily' => [
            'driver' => 'daily',
            'tap' => [Tapper::class.':compact'],
        ],
        'custom' => [
            'driver' => 'custom',
            'via' => CreateLogger::class,
        ],
        'graylog' => [
            'driver' => 'graylog',
        ],
    ],

];
