<?php

namespace App\Files;

final class DavForwardedCreate extends ForwardedCreate
{
    public function __construct(WebDavFilesystemService $dav)
    {
        parent::__construct($dav);
    }
}
