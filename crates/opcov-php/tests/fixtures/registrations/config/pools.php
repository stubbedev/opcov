<?php

return [

    'default' => 'primary',

    'instances' => [
        'primary' => [
            'driver' => 'sqs',
        ],
        'backup' => [
            'driver' => 'sync',
        ],
    ],

];
