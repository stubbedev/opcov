<?php

return [

    'default' => 'local',

    'disks' => [
        'local' => [
            'driver' => 'local',
        ],
        'backups' => [
            'driver' => 'dropbox',
        ],
    ],

];
