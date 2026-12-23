<?php

namespace App\Files;

final class ChildCreate extends ParentCreate
{
    public function __construct()
    {
        $this->filesystemService = new WebDavFilesystemService();
    }
}
