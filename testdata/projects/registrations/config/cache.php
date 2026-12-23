<?php

return [

    'default' => 'documents',

    'stores' => [
        'documents' => [
            'driver' => 'mongo',
        ],
        'file' => [
            'driver' => 'file',
        ],
    ],

];
