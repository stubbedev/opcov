<?php

return [

    'default' => 'mysql',

    'connections' => [
        'mysql' => [
            'driver' => 'mysql',
        ],
        'analytics' => [
            'driver' => 'mysql',
        ],
        'warehouse' => [
            'driver' => 'clickhouse',
        ],
    ],

    'redis' => [
        'client' => env('REDIS_CLIENT', 'phpredis'),
    ],

];
