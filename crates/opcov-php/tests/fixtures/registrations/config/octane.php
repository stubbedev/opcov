<?php

use App\Listeners\WarmCaches;

return [

    'listeners' => [
        'Laravel\Octane\Events\WorkerStarting' => [
            WarmCaches::class,
        ],
    ],

];
