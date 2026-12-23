<?php

namespace App\Search;

class FileSharedIndexer extends SharedIndexer
{
    public function __construct(FileIndexStrategy $file)
    {
        $this->strategy = $file;
    }
}
