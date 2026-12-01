<?php

namespace Illuminate\Filesystem;

use Closure;

class FilesystemAdapter
{
    /**
     * @var array
     */
    protected $config = [];

    /**
     * @var \Closure|null
     */
    protected $temporaryUrlCallback;

    /**
     * @param  \Closure  $callback
     * @return void
     */
    public function buildTemporaryUrlsUsing(Closure $callback)
    {
        $this->temporaryUrlCallback = $callback;
    }

    /**
     * @param  string  $path
     * @param  string  $url
     * @return string
     */
    protected function concatPathToUrl($url, $path)
    {
        return $url . $path;
    }
}
