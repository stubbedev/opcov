<?php

return [

    'default' => 'local',

    'cloud' => 'backups',

    'disks' => [
        'local' => [
            'driver' => 'local',
        ],
        'backups' => [
            'driver' => 'dropbox',
        ],
    ],

];
