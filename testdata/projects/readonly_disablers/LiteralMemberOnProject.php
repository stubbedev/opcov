<?php

namespace App\Disablers;

use App\Clones\RemoteDisk;

final class LiteralMemberOnProject
{
    public function call(RemoteDisk $disk): mixed
    {
        return $disk->{'setValue'}('label');
    }
}
