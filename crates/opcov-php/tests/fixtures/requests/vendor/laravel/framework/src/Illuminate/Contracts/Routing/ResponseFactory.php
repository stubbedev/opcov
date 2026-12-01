<?php

namespace Illuminate\Contracts\Routing;

interface ResponseFactory
{
    public function json($data = [], $status = 200, array $headers = [], $options = 0);

    public static function macro($name, $macro);
}
