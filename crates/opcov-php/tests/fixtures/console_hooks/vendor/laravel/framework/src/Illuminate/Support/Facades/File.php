<?php

namespace Illuminate\Support\Facades;

/**
 * @method static mixed requireOnce(string $path, array $data = [])
 * @method static \Symfony\Component\Finder\SplFileInfo[] allFiles(string $directory, bool $hidden = false)
 */
class File extends Facade
{
    protected static function getFacadeAccessor()
    {
        return 'files';
    }
}
