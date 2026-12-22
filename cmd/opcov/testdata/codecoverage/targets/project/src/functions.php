<?php

namespace App;

function helper(int $times): string
{
    $text = '';

    for ($i = 0; $i < $times; $i++) {
        $text .= 'x';
    }

    return $text;
}

\define('APP_READY', true);
