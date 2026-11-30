<?php

namespace App\Http;

class AvatarUploader extends BaseUploader
{
    public function store(): void
    {
        $this->disk->upload();
    }
}
