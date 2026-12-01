<?php

return [

    'defaults' => [
        'guard' => 'web',
        'provider' => 'users',
    ],

    'guards' => [
        'web' => [
            'driver' => 'session',
            'provider' => 'users',
        ],
        'api' => [
            'driver' => 'token',
            'provider' => 'directory',
        ],
    ],

    'providers' => [
        'users' => [
            'driver' => 'eloquent',
        ],
        'directory' => [
            'driver' => 'ldap',
        ],
    ],

];
