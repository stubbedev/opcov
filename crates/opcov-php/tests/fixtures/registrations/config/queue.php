<?php

return [

    'default' => 'redis',

    'connections' => [
        'redis' => [
            'driver' => 'redis',
        ],
        'fifo' => [
            'driver' => 'sqs-fifo',
        ],
    ],

];
