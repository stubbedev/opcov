<?php

use App\Data\Casts\AmountCast;
use App\Data\Transformers\AmountText;
use App\Values\Amount;

return [
    'casts' => [
        Amount::class => AmountCast::class,
    ],
    'transformers' => [
        Amount::class => AmountText::class,
    ],
];
