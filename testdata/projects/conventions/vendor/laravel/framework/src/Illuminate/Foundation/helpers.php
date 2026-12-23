<?php

use Illuminate\Http\Response;
use Illuminate\Routing\ResponseFactory;

/**
 * @param  \Illuminate\Contracts\View\View|string|array|null  $content
 * @param  int  $status
 * @param  array  $headers
 * @return ($content is null ? \Illuminate\Routing\ResponseFactory : \Illuminate\Http\Response)
 */
function response($content = null, $status = 200, array $headers = []): ResponseFactory|Response
{
    return new ResponseFactory();
}
