<?php

namespace App\Http;

class BannerUploader extends BaseUploader
{
    public function store(): void
    {
        $this->disk->upload();
    }
}
